package api

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"koncierge/internal/store"
)

func gest(id, ts int64) store.AuditEntry {
	return store.AuditEntry{ID: id, Ts: ts, Actor: "a", Action: "login"}
}

func chg(n, ts int64) AuditChange {
	return AuditChange{ID: fmt.Sprintf("c/w/%d", n), Cluster: "c", Event: store.Event{ID: n, TsHi: ts, TsLo: ts, Type: store.EvTopicCreated, Subject: "t"},
		Cursor: fmt.Sprintf("%d/%d/c", ts, n)}
}

func labels(p MergedPage) []string {
	var out []string
	for _, it := range p.Items {
		switch {
		case it.Action == ScanStopped:
			out = append(out, "stop")
		case it.ChangeID != "":
			out = append(out, it.ChangeID)
		default:
			out = append(out, fmt.Sprintf("g%d", it.ID))
		}
	}
	return out
}

// Pages follow one another without a gap or a repeat, though gestures and changes share milliseconds, and each stream advances
// only by what the page took of it.
func TestAuditMergePagesSuccessively(t *testing.T) {
	gestures := []store.AuditEntry{gest(9, 100), gest(8, 100), gest(7, 70), gest(6, 40), gest(5, 40)}
	changes := []AuditChange{chg(3, 100), chg(2, 70), chg(1, 40)}
	var got []string
	before, cbefore := int64(0), ""
	for n := 0; n < 10; n++ {
		var gs []store.AuditEntry
		for _, g := range gestures {
			if before == 0 || g.ID < before {
				gs = append(gs, g)
			}
		}
		cs := changes // after the cursor that was taken
		if cbefore != "" {
			cs = changes[slices.IndexFunc(changes, func(x AuditChange) bool { return x.Cursor == cbefore })+1:]
		}
		p := MergeAudit(MergeInput{Gestures: store.AuditPage{Entries: gs}, Changes: AuditChangePage{Changes: cs}, Before: before, CBefore: cbefore, Limit: 3})
		got = append(got, labels(p)...)
		if len(p.Items) == 0 {
			break
		}
		for _, it := range p.Items {
			if it.ChangeID != "" {
				cbefore = it.Cursor
			} else {
				before = it.ID
			}
		}
	}
	// A gesture first at the same millisecond, then by number.
	if want := []string{"g9", "g8", "c/w/3", "g7", "c/w/2", "g6", "g5", "c/w/1"}; !slices.Equal(got, want) {
		t.Errorf("pages of 3: %v, want %v", got, want)
	}
}

// A stream with nothing does not stop the other; and the element of a stop carries the cursors.
func TestAuditMergeEmptyStreamAndStop(t *testing.T) {
	p := MergeAudit(MergeInput{Gestures: store.AuditPage{Entries: []store.AuditEntry{gest(2, 10), gest(1, 5)}}, Limit: 5})
	if !slices.Equal(labels(p), []string{"g2", "g1"}) {
		t.Errorf("no changes: %v", labels(p))
	}
	p = MergeAudit(MergeInput{Changes: AuditChangePage{Changes: []AuditChange{chg(2, 10), chg(1, 5)}}, Limit: 1})
	if !slices.Equal(labels(p), []string{"c/w/2"}) {
		t.Errorf("no gestures: %v", labels(p))
	}
	// Gestures were searched for a text and stopped at the date 50 with cursor 41 (before): what the changes hold older than 50
	// waits; the element says where each stream goes on.
	p = MergeAudit(MergeInput{
		Gestures: store.AuditPage{Entries: []store.AuditEntry{gest(60, 90)}, Stopped: true, Cursor: 41, ScannedTo: 50},
		Changes:  AuditChangePage{Changes: []AuditChange{chg(5, 80), chg(4, 30)}},
		Before:   0, Limit: 10,
	})
	if !slices.Equal(labels(p), []string{"g60", "c/w/5", "stop"}) {
		t.Fatalf("stop: %v", labels(p))
	}
	var d struct {
		Before    int64  `json:"before"`
		CBefore   string `json:"cbefore"`
		ScannedTo int64  `json:"scanned_to"`
	}
	json.Unmarshal(p.Items[2].Details, &d)
	if d.Before != 41 || d.CBefore != "80/5/c" || d.ScannedTo != 50 {
		t.Errorf("the element of the stop: %+v", d)
	}
	// A full page is never a stop.
	p = MergeAudit(MergeInput{Gestures: store.AuditPage{Entries: []store.AuditEntry{gest(60, 90)}, Stopped: true, Cursor: 41, ScannedTo: 50}, Limit: 1})
	if !slices.Equal(labels(p), []string{"g60"}) {
		t.Errorf("full: %v", labels(p))
	}
	// The change carries its gesture and its nature.
	p = MergeAudit(MergeInput{Changes: AuditChangePage{Changes: []AuditChange{{ID: "c/w/1", Cluster: "c", Gesture: 12, Cursor: "5/1/c", Event: store.Event{ID: 1, TsHi: 5, Type: store.EvACLAdded, Subject: "Topic:x"}}}}, Limit: 5})
	if it := p.Items[0]; it.Gesture != 12 || it.Nature != store.NatureChange || it.Family != store.FamilyACL || it.Action != "change.acl_added" || it.Target != "c/Topic:x" {
		t.Errorf("a change: %+v", it)
	}
}

// stopOf reads the cursors that the element of a stop carries.
func stopOf(t *testing.T, p MergedPage) (before int64, cbefore string) {
	t.Helper()
	last := p.Items[len(p.Items)-1]
	if last.Action != ScanStopped {
		t.Fatalf("the page does not end on a stop: %v", labels(p))
	}
	var d struct {
		Before  int64  `json:"before"`
		CBefore string `json:"cbefore"`
	}
	json.Unmarshal(last.Details, &d)
	return d.Before, d.CBefore
}

// Both streams stopped on their budget, the changes later than the gestures: the page is complete down to the later stop only. What the
// gestures held between the two stops and the page left is read again from the last gesture taken: their own cursor, far below, would
// skip it. A stream the page took whole goes on from its own cursor.
func TestAuditMergeTwoStoppedStreamsLeaveNothingBehind(t *testing.T) {
	gestures := store.AuditPage{Entries: []store.AuditEntry{gest(60, 90), gest(55, 70), gest(52, 60)}, Stopped: true, Cursor: 41, ScannedTo: 50}
	changes := AuditChangePage{Changes: []AuditChange{chg(5, 80), chg(4, 75)}, Stopped: true, Cursor: "70/3/c", StopTS: 65}
	p := MergeAudit(MergeInput{Gestures: gestures, Changes: changes, Limit: 10})
	if want := []string{"g60", "c/w/5", "c/w/4", "g55", "stop"}; !slices.Equal(labels(p), want) {
		t.Fatalf("page: %v, want %v", labels(p), want)
	}
	before, cbefore := stopOf(t, p)
	if before != 55 {
		t.Errorf("the gestures go on from %d: g52 (date 60, under the stop of the changes at 65) would be skipped by 41", before)
	}
	if cbefore != "70/3/c" {
		t.Errorf("the changes, all taken, go on from their own cursor: %q", cbefore)
	}
	// The stop of the gestures is the later one and the page took them whole: their cursor; the changes left some behind.
	gestures = store.AuditPage{Entries: []store.AuditEntry{gest(60, 90), gest(55, 70)}, Stopped: true, Cursor: 41, ScannedTo: 68}
	changes = AuditChangePage{Changes: []AuditChange{chg(5, 80), chg(4, 66)}, Stopped: true, Cursor: "60/3/c", StopTS: 60}
	p = MergeAudit(MergeInput{Gestures: gestures, Changes: changes, Limit: 10})
	before, cbefore = stopOf(t, p)
	if before != 41 || cbefore != "80/5/c" {
		t.Errorf("gestures taken whole, changes not: before=%d cbefore=%q, want 41 and the last change taken", before, cbefore)
	}
}

// The clock of the machine went back: the numbers of the journal grow while its dates fall and rise. A date that falls under the stop ends
// the page, but what is left behind is read again by number from the last entry taken, whatever its date.
func TestAuditMergeSurvivesAClockThatWentBack(t *testing.T) {
	gestures := store.AuditPage{Entries: []store.AuditEntry{gest(20, 100), gest(19, 90), gest(18, 300), gest(17, 80)}, Stopped: true, Cursor: 10, ScannedTo: 70}
	changes := AuditChangePage{Changes: []AuditChange{chg(7, 97)}, Stopped: true, Cursor: "97/7/c", StopTS: 95}
	p := MergeAudit(MergeInput{Gestures: gestures, Changes: changes, Limit: 10})
	before, _ := stopOf(t, p)
	if before != 20 {
		t.Fatalf("the gestures go on from %d, want 20 (the last one taken): %v", before, labels(p))
	}
	// Going on from there reads g19, g18, g17 again: nothing is lost.
	var rest []store.AuditEntry
	for _, g := range gestures.Entries {
		if g.ID < before {
			rest = append(rest, g)
		}
	}
	p2 := MergeAudit(MergeInput{Gestures: store.AuditPage{Entries: rest}, Before: before, Limit: 10})
	if want := []string{"g19", "g18", "g17"}; !slices.Equal(labels(p2), want) {
		t.Errorf("second page: %v, want %v", labels(p2), want)
	}
	// With the dates alone, a gesture at 300 after a gesture at 100 is not "older": the page takes entries in the order of the stream,
	// and the cursor is the number of the last one.
	p3 := MergeAudit(MergeInput{Gestures: store.AuditPage{Entries: []store.AuditEntry{gest(3, 50), gest(2, 400), gest(1, 40)}}, Limit: 2})
	if !slices.Equal(labels(p3), []string{"g3", "g2"}) {
		t.Errorf("a clock set back: %v", labels(p3))
	}
}

// The clusters whose changes could not be read are served, as an element of their own after the lines (never one of them).
func TestAuditMergeServesTheClustersItCouldNotRead(t *testing.T) {
	p := MergeAudit(MergeInput{Gestures: store.AuditPage{Entries: []store.AuditEntry{gest(2, 10)}}, Changes: AuditChangePage{Missing: []string{"ams1", "par1"}}, Limit: 5})
	if want := []string{"g2", ChangesMissing}; len(p.Items) != 2 || p.Items[1].Action != ChangesMissing {
		t.Fatalf("page: %v, want %v", labels(p), want)
	}
	var d struct{ Clusters []string }
	json.Unmarshal(p.Items[1].Details, &d)
	if !slices.Equal(d.Clusters, []string{"ams1", "par1"}) {
		t.Errorf("clusters: %v", d.Clusters)
	}
	if p = MergeAudit(MergeInput{Gestures: store.AuditPage{Entries: []store.AuditEntry{gest(2, 10)}}, Limit: 5}); len(p.Items) != 1 {
		t.Errorf("nothing missing, nothing served: %v", labels(p))
	}
}

// A change of replicas tied to a job of moves carries the job, its kind, its target and who launched it, and the family moves.
func TestAuditMergeCarriesTheJobOfAChangeOfReplicas(t *testing.T) {
	c := AuditChange{ID: "c/w/9", Cluster: "c", Event: store.Event{ID: 9, TsHi: 5, TsLo: 4, Type: store.EvReplicasChanged, Subject: "orders/3"},
		Cursor: "5/9/c", Job: 48, JobKind: "placement.rebalance", JobTarget: "family:payments", JobActor: "m.leroy"}
	page := MergeAudit(MergeInput{Changes: AuditChangePage{Changes: []AuditChange{c, chg(1, 3)}}, Limit: 10})
	it := page.Items[0]
	if it.Job != 48 || it.JobKind != "placement.rebalance" || it.JobTarget != "family:payments" || it.JobActor != "m.leroy" || it.Family != store.FamilyMoves || it.Action != "change.replicas_changed" {
		t.Errorf("%+v", it)
	}
	if page.Items[1].Job != 0 {
		t.Errorf("another change: %+v", page.Items[1])
	}
	raw, _ := json.Marshal(it)
	if !json.Valid(raw) || string(raw) == "" {
		t.Fatal("json")
	}
}
