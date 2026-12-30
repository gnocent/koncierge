package operations

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

func TestReportOfAnOperation(t *testing.T) {
	f := newFake(2)
	before := f.snap(nil)
	f.stop(1)
	f.start(true, 1) // led by the others now: not preferred
	cur := f.snap(nil)
	chk, _ := json.Marshal(Checks{At: 900, Verdict: VerdictSame})
	st := State{Op: store.Operation{ID: 1, Started: 100}, Before: before, Cur: cur, Units: []store.OperationUnit{
		{Unit: "h1", State: store.UnitChecked, Down: 200, Back: 400, Synced: 700, Restarts: 1, Checks: chk},
		{Unit: "h2", State: store.UnitChecked, Down: 800, Back: 800, Synced: 850, Restarts: 1, Deduced: true, Early: true},
		{Unit: "h3", State: store.UnitPending},
		{Unit: "h4", State: store.UnitMarked, MarkedBy: "alice"},
		{Unit: "h5", State: store.UnitDown, Down: 950, Restarts: 2, Overlap: true},
	}}
	eps := []store.Episode{
		{ID: 1, Alert: "machine_lost:h1", Kind: "machine_lost", Subject: "h1", Opened: 200, Closed: 400, Notified: 210}, // went out: carried partitions
		{ID: 2, Alert: "replicas_out_of_isr", Kind: "replicas_out_of_isr", Opened: 400, Closed: 700},                    // expected, nothing sent
		{ID: 3, Alert: "under_min_isr", Kind: "under_min_isr", Opened: 250, Closed: 390, Notified: 260},
		{ID: 4, Alert: "disk_full:x", Kind: "disk_full", Subject: "x", Opened: 300}, // under a silence
		{ID: 5, Alert: "group_lag:g", Kind: "group_lag", Subject: "g", Opened: 300, Notified: 310},
	}
	sil := []store.Silence{{Cluster: "c", Object: "x", Until: 5000, Created: 100}}
	rp := BuildReport(ReportInput{Op: st.Op, End: 1000, State: st, Expected: []ExpectedAlert{{ID: "replicas_out_of_isr"}}, Episodes: eps, Silences: sil})
	must(t, rp.Duration == 900 && rp.Restarts == 4, "%+v", rp)
	must(t, len(rp.Forgotten) == 1 && rp.Forgotten[0] == "h3" && len(rp.Unseen) == 1 && rp.Unseen[0] == "h4", "%+v %+v", rp.Forgotten, rp.Unseen)
	must(t, len(rp.Expected) == 1 && rp.Expected[0].ID == 2 && len(rp.Silenced) == 1 && rp.Silenced[0].ID == 4 && len(rp.Sent) == 3, "%+v", rp)
	kinds := map[string]int{}
	for _, r := range rp.Risks {
		kinds[r.Kind]++
	}
	must(t, kinds[RiskLossSent] == 1 && kinds[RiskUnderMinISR] == 1 && kinds[RiskOverlap] == 1 && kinds[RiskEarly] == 1, "%v", kinds)
	must(t, rp.NotPreferred > 0, "the leaders of the stopped broker are not back: %d", rp.NotPreferred)
	var prev int64
	for _, e := range rp.Sequence {
		must(t, e.At >= prev, "the sequence is not in time: %+v", rp.Sequence)
		prev = e.At
	}
	must(t, rp.Sequence[0].Kind == SeqDown && rp.Sequence[0].Unit == "h1", "%+v", rp.Sequence)
}

// The report is frozen when the operation ends.
func TestRunnerFreezesTheReportAtTheEnd(t *testing.T) {
	g := newRig(t)
	g.declare(1000, 100_000, "machine")
	g.step()
	g.f.at = 2000
	g.step()
	g.f.at = 3000
	g.f.stop(1, 2)
	g.clk.Set(time.UnixMilli(3000))
	g.step()
	ended, err := g.r.End(context.Background(), g.id, "alice")
	must(t, err == nil && ended, "%v %v", ended, err)
	o := g.op()
	var rp Report
	must(t, json.Unmarshal(o.Report, &rp) == nil && rp.EndedBy == store.OperationEndedByPerson && rp.Restarts == 1 && len(rp.Forgotten) == 3, "%s", o.Report)
}

// A silence lifted before the alert, or made after it ended, did not hold it: it stays linked to its root.
func TestReportIgnoresASilenceThatDoesNotOverlap(t *testing.T) {
	f := newFake(1)
	st := State{Op: store.Operation{ID: 1, Started: 100}, Before: f.snap(nil), Cur: f.snap(nil)}
	eps := []store.Episode{{ID: 1, Alert: "group_lag:g", Kind: "group_lag", Subject: "g", Opened: 300, Closed: 500, Root: 9}}
	for _, c := range []struct {
		created, until int64
		silenced       bool
	}{{100, 300, false}, {500, 900, false}, {100, 301, true}, {499, 900, true}} {
		sil := []store.Silence{{Created: c.created, Until: c.until}}
		rp := BuildReport(ReportInput{Op: st.Op, End: 1000, State: st, Episodes: eps, Silences: sil})
		must(t, (len(rp.Silenced) == 1) == c.silenced && (len(rp.Linked) == 1) != c.silenced, "%+v: %+v %+v", c, rp.Silenced, rp.Linked)
	}
}

func TestHeldAlertsLastedOnly(t *testing.T) {
	// "brief" has no episode: it did not last long enough to go out.
	expected := []ExpectedAlert{{ID: "brief"}, {ID: "sent"}, {ID: "held"}}
	eps := []store.Episode{{ID: 1, Alert: "sent", Notified: 210}, {ID: 2, Alert: "held"}, {ID: 3, Alert: "other"}}
	got := heldOf(expected, eps)
	must(t, len(got) == 1 && got[0].ID == 2, "%+v", got)
}

// One silence per object covers an alert only when they ran together at some instant of it.
func TestReportWantsObjectSilencesAtOneInstant(t *testing.T) {
	f := newFake(1)
	st := State{Op: store.Operation{ID: 1, Started: 100}, Before: f.snap(nil), Cur: f.snap(nil)}
	eps := []store.Episode{{ID: 1, Alert: "growing_lag", Kind: "growing_lag", Items: []string{"a", "b"}, Total: 2, Opened: 200, Closed: 900, Root: 9}}
	for _, c := range []struct {
		created  int64
		silenced bool
	}{{700, false}, {250, true}} {
		sil := []store.Silence{{Object: "a", Created: 100, Until: 300}, {Object: "b", Created: c.created, Until: 1000}}
		rp := BuildReport(ReportInput{Op: st.Op, End: 1000, State: st, Episodes: eps, Silences: sil})
		must(t, (len(rp.Silenced) == 1) == c.silenced && (len(rp.Linked) == 1) != c.silenced, "%+v: %+v %+v", c, rp.Silenced, rp.Linked)
	}
}

func TestHeldAlertsOverlapTheExpectation(t *testing.T) {
	expected := []ExpectedAlert{{ID: "agent_silent", From: 100, To: 200}}
	eps := []store.Episode{
		{ID: 1, Alert: "agent_silent", Opened: 80, Closed: 250},
		{ID: 2, Alert: "agent_silent", Opened: 500, Closed: 600}, // another one, hours later
		{ID: 3, Alert: "agent_silent", Opened: 10, Closed: 90},
	}
	got := heldAlerts(expected, eps, 50)
	must(t, len(got) == 1 && got[0].From == 100 && got[0].To == 200, "%+v", got)
}

// A partition that waits for its preferred replica is told apart: the election is for the others only.
func TestNotPreferredTellsWhatWaitsForItsBroker(t *testing.T) {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1}, {ID: 2}}, Topics: []source.Topic{{Name: "t", Partitions: []source.Partition{
		{ID: 0, Leader: 2, Replicas: []int32{1, 2}, ISR: []int32{1, 2}}, // an election gives it back
		{ID: 1, Leader: 2, Replicas: []int32{1, 2}, ISR: []int32{2}},    // waits for broker 1
		{ID: 2, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1, 2}},
	}}}}
	s := TakeSnapshot(diag.Input{Topology: topo}, nil)
	must(t, NotPreferred(s) == 2 && NotPreferredWaiting(s) == 1, "%d away, %d waiting", NotPreferred(s), NotPreferredWaiting(s))
}

// An episode dated as told that no channel received is not sent, and is no loss sent.
func TestReportSeparatesWhatNoChannelReceived(t *testing.T) {
	st := State{Op: store.Operation{ID: 1, Started: 100}, Units: []store.OperationUnit{}}
	eps := []store.Episode{
		{ID: 1, Alert: "machine_lost:h1", Kind: "machine_lost", Subject: "h1", Opened: 200, Closed: 400, Notified: 210},
		{ID: 2, Alert: "machine_lost:h2", Kind: "machine_lost", Subject: "h2", Opened: 200, Closed: 400, Notified: 210},
	}
	rp := BuildReport(ReportInput{Op: st.Op, End: 1000, State: st, Episodes: eps, Unsent: map[int64]bool{2: true}})
	must(t, len(rp.Sent) == 1 && rp.Sent[0].ID == 1 && len(rp.Unsent) == 1 && rp.Unsent[0].ID == 2, "%+v %+v", rp.Sent, rp.Unsent)
	losses := 0
	for _, r := range rp.Risks {
		if r.Kind == RiskLossSent {
			losses++
		}
	}
	must(t, losses == 1, "%+v", rp.Risks)
	must(t, len(BuildReport(ReportInput{Op: st.Op, End: 1000, State: st, Episodes: eps}).Unsent) == 0, "nil: all went out")
}
