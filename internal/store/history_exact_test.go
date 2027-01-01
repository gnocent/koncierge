package store

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"koncierge/internal/source"
)

// exactEnv is a history with its first capture done, and the date of the next two.
func exactEnv(t *testing.T) (*henv, *source.Topology) {
	t.Helper()
	e := newHEnv(t)
	first := baseTopo(hist0.UnixMilli())
	e.ingest(first, CaptureOK)
	return e, first
}

func (e *henv) ingestWith(topo *source.Topology, ex *Exact) (Capture, []Event) {
	e.t.Helper()
	c, evs, err := e.h.IngestWith(e.ctx, topo, CaptureOK, 250*time.Millisecond, ex)
	if err != nil {
		e.t.Fatalf("ingest at %d: %v", topo.At, err)
	}
	return c, evs
}

// A rebalance the stream read is in the journal at its own date, not at the date of the capture
// that comes after it, with what the stream knows of it.
func TestAnExactRebalanceIsWrittenAtItsDate(t *testing.T) {
	e, first := exactEnv(t)
	second := next(first, 30*time.Second)
	at := first.At + 12_345
	c, evs := e.ingestWith(second, &Exact{Rebalances: []Rebalance{{
		At: at, Group: "billing", Generation: 5, Previous: 4, Joined: []string{"m3"}, Left: []string{"m2"},
		Members: 2, Protocol: "range", DurationMs: 3200,
	}}})
	_ = c
	wantEvents(t, evs, EvGroupRebalanced)
	ev := evs[0]
	if ev.TsHi != at || ev.TsLo != 0 || ev.Subject != "billing" || ev.Severity != SevInfo {
		t.Fatalf("event %+v", ev)
	}
	var d map[string]any
	if err := json.Unmarshal(ev.Details, &d); err != nil {
		t.Fatal(err)
	}
	if d["generation"] != 5.0 || d["previous_generation"] != 4.0 || d["members"] != 2.0 || d["duration_ms"] != 3200.0 || d["protocol"] != "range" ||
		!slices.Equal(anyStrings(d["joined"]), []string{"m3"}) || !slices.Equal(anyStrings(d["left"]), []string{"m2"}) {
		t.Errorf("details %s", ev.Details)
	}
	if _, has := d["baseline"]; has {
		t.Errorf("a rebalance of a known group is no baseline: %s", ev.Details)
	}
	// It is read back from the journal, with the date.
	read, _, err := e.h.Events(e.ctx, first.At, second.At, []string{EvGroupRebalanced}, 10, nil)
	if err != nil || len(read) != 1 || read[0].TsHi != at {
		t.Fatalf("read back: %+v %v", read, err)
	}
}

// The leader and the time of the assignment go into the details when the stream knew them.
func TestAnExactRebalanceCarriesItsLeaderAndItsAssignTime(t *testing.T) {
	e, first := exactEnv(t)
	second := next(first, 30*time.Second)
	_, evs := e.ingestWith(second, &Exact{Rebalances: []Rebalance{{At: first.At + 5000, Group: "billing", Generation: 5, Previous: 4, Members: 2,
		Leader: "m1-abc", LeaderClientID: "billing-1", LeaderHost: "10.0.3.14", AssignMs: 14000}}})
	wantEvents(t, evs, EvGroupRebalanced)
	var d map[string]any
	if err := json.Unmarshal(evs[0].Details, &d); err != nil {
		t.Fatal(err)
	}
	if d["leader_member"] != "m1-abc" || d["leader"] != "billing-1" || d["leader_host"] != "10.0.3.14" || d["assign_ms"] != 14000.0 {
		t.Errorf("details %s", evs[0].Details)
	}
}

func anyStrings(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}

// What a rebalance has no figure for is left out of its details.
func TestTheDetailsOfAnExactRebalanceLeaveOutWhatIsUnknown(t *testing.T) {
	e, first := exactEnv(t)
	second := next(first, 30*time.Second)
	_, evs := e.ingestWith(second, &Exact{Rebalances: []Rebalance{{At: first.At + 1000, Group: "fresh", Generation: 1, Previous: -1, Baseline: true, Joined: []string{"a", "b"}, Members: 2}}})
	var d map[string]any
	if err := json.Unmarshal(evs[0].Details, &d); err != nil {
		t.Fatal(err)
	}
	if _, has := d["previous_generation"]; has {
		t.Errorf("no previous generation: %s", evs[0].Details)
	}
	if _, has := d["duration_ms"]; has {
		t.Errorf("no duration seen: %s", evs[0].Details)
	}
	if d["baseline"] != true {
		t.Errorf("a first sight is a baseline: %s", evs[0].Details)
	}
}

// The journal and the export read it by date, past the last capture only: an event is never
// dated before the last write nor after the capture that carries it.
func TestAnExactRebalanceIsDatedWithinTheCapture(t *testing.T) {
	e, first := exactEnv(t)
	second := next(first, 30*time.Second)
	_, evs := e.ingestWith(second, &Exact{Rebalances: []Rebalance{
		{At: first.At - 5000, Group: "billing", Generation: 2, Previous: 1, Members: 2},   // read late
		{At: second.At + 800, Group: "analytics", Generation: 2, Previous: 1, Members: 1}, // after the date of the capture
	}})
	wantEvents(t, evs, EvGroupRebalanced, EvGroupRebalanced)
	got := map[string]int64{}
	for _, ev := range evs {
		got[ev.Subject] = ev.TsHi
	}
	if got["billing"] != first.At || got["analytics"] != second.At {
		t.Errorf("dates %v, want billing %d and analytics %d", got, first.At, second.At)
	}
}

// A group whose changes the stream explains is not deduced from the captures: nothing for its state,
// nothing for its members. The others are, as before; and the history of the group is kept either way.
func TestACaptureDoesNotDeduceWhatTheStreamTells(t *testing.T) {
	change := func(t *source.Topology) {
		for _, name := range []string{"billing", "analytics"} {
			g := t.Group(name)
			g.State = "PreparingRebalance"
			g.Members = []source.Member{{ID: name + "-new", ClientID: "c", ClientHost: "/10.0.0.9"}}
		}
	}
	// Without the stream, both are deduced.
	e, first := exactEnv(t)
	second := next(first, 30*time.Second)
	change(second)
	_, evs := e.ingestWith(second, nil)
	wantEvents(t, evs, EvGroupStateChanged, EvGroupStateChanged, EvGroupMembersChanged, EvGroupMembersChanged)

	// With it, for billing only.
	e, first = exactEnv(t)
	second = next(first, 30*time.Second)
	change(second)
	_, evs = e.ingestWith(second, &Exact{Explained: func(g *source.Group) bool { return g.Name == "billing" }})
	wantEvents(t, evs, EvGroupStateChanged, EvGroupMembersChanged)
	for _, ev := range evs {
		if ev.Subject != "analytics" {
			t.Errorf("deduced for %s, which the stream tells: %+v", ev.Subject, ev)
		}
	}
	// The group still has its new interval: the page of the group at that date shows it.
	e.assertState(second)

	// A group that was not changed, or only created, deduces the same with or without.
	e, first = exactEnv(t)
	second = next(first, 30*time.Second)
	second.Groups = append(second.Groups, source.Group{Name: "newcomer", State: "Stable", Type: "classic", ProtocolType: "consumer", Coordinator: 1})
	second.Sort()
	_, evs = e.ingestWith(second, &Exact{Explained: func(*source.Group) bool { return true }})
	wantEvents(t, evs, EvGroupCreated)
}

// A group that the stream tells, seen in the middle of a rebalance, is not deduced: the record that the
// stream reads when the group is stable again says who came and went (recorded on a real Kafka: a
// capture in the 6 s of a rebalance wrote a state and a member change, and the rebalance came after).
func TestAGroupInTheMiddleOfARebalanceTheStreamTellsIsNotDeduced(t *testing.T) {
	tells := func(g *source.Group) bool { return g.Name == "billing" }
	e, first := exactEnv(t)
	second := next(first, 30*time.Second)
	rebalancing(second)
	_, evs := e.ingestWith(second, &Exact{Tells: tells})
	wantEvents(t, evs)

	// Stable again with its third member: the rebalance is the only thing told.
	third := next(second, 30*time.Second)
	third.Group("billing").State = "Stable"
	_, evs = e.ingestWith(third, &Exact{Tells: tells, Explained: tells, Rebalances: []Rebalance{{
		At: second.At + 20_000, Group: "billing", Generation: 6, Previous: 5, Joined: []string{"m3"}, Members: 3}}})
	wantEvents(t, evs, EvGroupRebalanced)

	// What the group is at the end is what the history holds.
	e.assertState(third)
}

// rebalancing puts billing in the middle of a rebalance: a third member has joined.
func rebalancing(t *source.Topology) {
	g := t.Group("billing")
	g.State = "PreparingRebalance"
	if !slices.ContainsFunc(g.Members, func(m source.Member) bool { return m.ID == "m3" }) {
		g.Members = append(g.Members, source.Member{ID: "m3", ClientID: "c", ClientHost: "/10.0.0.3"})
	}
}

// A group that stays in the middle of a rebalance does not wait for ever: past the grace the captures
// say it, once, from the state it was in.
func TestAGroupThatStaysInTheMiddleOfARebalancePastTheGraceIsDeducedOnce(t *testing.T) {
	tells := &Exact{Tells: func(g *source.Group) bool { return g.Name == "billing" }}
	e, first := exactEnv(t)
	at := first
	var got [][]string
	for _, step := range []time.Duration{30 * time.Second, 30 * time.Second, 90 * time.Second, 30 * time.Second} { // +30, +60, +150, +180
		at = next(at, step)
		rebalancing(at)
		_, evs := e.ingestWith(at, tells)
		got = append(got, eventTypes(evs))
		if len(evs) > 0 && evs[0].Type == EvGroupStateChanged {
			var d map[string]any
			if err := json.Unmarshal(evs[0].Details, &d); err != nil || d["from"] != "Stable" || d["to"] != "PreparingRebalance" {
				t.Errorf("the state change: %s %v", evs[0].Details, err)
			}
		}
	}
	want := [][]string{nil, nil, {EvGroupMembersChanged, EvGroupStateChanged}, nil}
	for i := range want {
		if !slices.Equal(got[i], want[i]) {
			t.Errorf("capture %d: events %v, want %v", i+1, got[i], want[i])
		}
	}
}

// A broker that left is dated by the last time it fetched from the controller, when the quorum
// says it: the capture only saw it was gone.
func TestABrokerThatLeftIsDatedByItsLastFetch(t *testing.T) {
	gone := func(t *source.Topology) {
		t.Brokers = slices.DeleteFunc(t.Brokers, func(b source.Broker) bool { return b.ID == 2 })
		t.LogDirs = slices.DeleteFunc(t.LogDirs, func(d source.LogDir) bool { return d.Broker == 2 })
		t.ReplicaSizes = nil
	}
	for _, c := range []struct {
		name        string
		lastFetch   func(first, second int64) map[int32]int64
		wantHi      func(first, second int64) int64
		wantLo      func(first, second int64) int64
		wantFetchIn bool
	}{
		{"between the captures", func(f, s int64) map[int32]int64 { return map[int32]int64{2: f + 11_000} },
			func(f, s int64) int64 { return f + 11_000 }, func(f, s int64) int64 { return f }, true},
		{"before the last capture, which still listed it: the date is not the capture's to give, it is not told exact", func(f, s int64) map[int32]int64 { return map[int32]int64{2: f - 2_000} },
			func(f, s int64) int64 { return s }, func(f, s int64) int64 { return f }, true},
		{"after the capture", func(f, s int64) map[int32]int64 { return map[int32]int64{2: s + 500} },
			func(f, s int64) int64 { return s }, func(f, s int64) int64 { return f }, true},
		{"a fetch the quorum does not give", func(f, s int64) map[int32]int64 { return map[int32]int64{4: f + 11_000} },
			func(f, s int64) int64 { return s }, func(f, s int64) int64 { return f }, false},
		{"no value, as the leader of the quorum has", func(f, s int64) map[int32]int64 { return map[int32]int64{2: 0} },
			func(f, s int64) int64 { return s }, func(f, s int64) int64 { return f }, false},
		{"no quorum", func(f, s int64) map[int32]int64 { return nil },
			func(f, s int64) int64 { return s }, func(f, s int64) int64 { return f }, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, first := exactEnv(t)
			second := next(first, 30*time.Second)
			gone(second)
			second.Quorum.LastFetch = c.lastFetch(first.At, second.At)
			_, evs := e.ingestWith(second, nil)
			ev := eventOf(t, evs, EvBrokerLeft)
			if ev.TsHi != c.wantHi(first.At, second.At) || ev.TsLo != c.wantLo(first.At, second.At) || ev.Subject != "2" {
				t.Errorf("event %+v, want ts_lo %d and ts_hi %d", ev, c.wantLo(first.At, second.At), c.wantHi(first.At, second.At))
			}
			var d map[string]any
			if err := json.Unmarshal(ev.Details, &d); err != nil {
				t.Fatal(err)
			}
			if _, has := d["last_fetch"]; has != c.wantFetchIn || d["host"] != "kafka-a" {
				t.Errorf("details %s, last_fetch expected: %v", ev.Details, c.wantFetchIn)
			}
		})
	}
}

// An event is stored in the file of the week of its capture, and read from the weeks of its dates: it
// never has a date before the start of that week, whatever the date another source gives it.
func TestAnExactEventStaysInTheWeekOfItsFile(t *testing.T) {
	e := newHEnv(t)
	sunday := time.Date(2026, 11, 1, 23, 59, 40, 0, time.UTC) // the last seconds of 2026-W44
	monday := time.Date(2026, 11, 2, 0, 0, 20, 0, time.UTC)
	first := baseTopo(sunday.UnixMilli())
	e.ingest(first, CaptureOK)
	second := next(first, monday.Sub(sunday))
	week := WeekOf(second.At).FromMs
	_, evs := e.ingestWith(second, &Exact{Rebalances: []Rebalance{{At: sunday.Add(10 * time.Second).UnixMilli(), Group: "billing", Generation: 2, Previous: 1, Members: 2}}})
	if len(evs) != 1 || evs[0].TsHi < week {
		t.Fatalf("the event is dated before the week of its file: %+v (the week starts at %d)", evs, week)
	}
	read, _, err := e.h.Events(e.ctx, week, second.At, []string{EvGroupRebalanced}, 10, nil)
	if err != nil || len(read) != 1 {
		t.Errorf("read from the start of the week: %+v %v", read, err)
	}
	// A broker that left, dated by a last fetch of the week before, is bound the same way.
	third := next(second, 30*time.Second)
	third.Brokers = slices.DeleteFunc(third.Brokers, func(b source.Broker) bool { return b.ID == 2 })
	third.Quorum.LastFetch = map[int32]int64{2: week - 1}
	_, evs = e.ingestWith(third, nil)
	if ev := eventOf(t, evs, EvBrokerLeft); ev.TsHi < week {
		t.Errorf("a departure dated before the week of its file: %+v", ev)
	}
}

// A group whose positions went back is one event at the date of the commit: the partitions with their
// two offsets, the messages to read again, and who did it. By Koncierge it is info and carries its audit.
func TestAnExactRewindIsWrittenAtItsDate(t *testing.T) {
	e, first := exactEnv(t)
	second := next(first, 30*time.Second)
	at := first.At + 12_345
	parts := []RewoundPartition{{"orders", 0, 1000, 40}, {"orders", 1, 500, 500 - 7}}
	_, evs := e.ingestWith(second, &Exact{Rewinds: []Rewind{
		{At: at, Group: "billing", Partitions: parts, By: RewoundOutside},
		{At: at, Group: "reporting", Partitions: parts[:1], By: RewoundByKoncierge, AuditID: 42},
	}})
	wantEvents(t, evs, EvOffsetsRewound, EvOffsetsRewound)
	out, by := eventsAbout(evs, "billing"), eventsAbout(evs, "reporting")
	if len(out) != 1 || len(by) != 1 {
		t.Fatalf("events %+v", evs)
	}
	if out[0].TsHi != at || out[0].TsLo != 0 || out[0].Severity != SevWarn {
		t.Fatalf("outside: %+v", out[0])
	}
	var d struct {
		Partitions      []map[string]any
		PartitionsTotal int `json:"partitions_total"`
		Messages        int64
		By              string
		AuditID         int64 `json:"audit_id"`
	}
	if err := json.Unmarshal(out[0].Details, &d); err != nil {
		t.Fatal(err)
	}
	if d.By != "outside" || d.Messages != 960+7 || d.PartitionsTotal != 2 || len(d.Partitions) != 2 || d.AuditID != 0 ||
		d.Partitions[0]["topic"] != "orders" || d.Partitions[0]["old"] != 1000.0 || d.Partitions[0]["new"] != 40.0 {
		t.Errorf("details %s", out[0].Details)
	}
	if by[0].Severity != SevInfo {
		t.Errorf("by Koncierge is info: %+v", by[0])
	}
	if err := json.Unmarshal(by[0].Details, &d); err != nil || d.By != "koncierge" || d.AuditID != 42 {
		t.Errorf("details %s", by[0].Details)
	}
}

// A capture that saw it gives the bounds of the two captures, and a reset of thousands of partitions
// lists the first ones and counts them all.
func TestARewindOfThousandsOfPartitionsListsTheFirstOnes(t *testing.T) {
	e, first := exactEnv(t)
	second := next(first, 30*time.Second)
	var parts []RewoundPartition
	for i := range 3000 {
		parts = append(parts, RewoundPartition{"big", int32(i), 10, 0})
	}
	_, evs := e.ingestWith(second, &Exact{Rewinds: []Rewind{{At: second.At, FromMs: first.At, Group: "g", Partitions: parts, By: RewoundOutside}}})
	wantEvents(t, evs, EvOffsetsRewound)
	if evs[0].TsLo != first.At || evs[0].TsHi != second.At {
		t.Errorf("bounds %d %d", evs[0].TsLo, evs[0].TsHi)
	}
	var d struct {
		Partitions      []any
		PartitionsTotal int `json:"partitions_total"`
		Messages        int64
	}
	if err := json.Unmarshal(evs[0].Details, &d); err != nil || len(d.Partitions) != maxRewoundListed || d.PartitionsTotal != 3000 || d.Messages != 30000 {
		t.Errorf("%d listed, %d total, %d messages: %v", len(d.Partitions), d.PartitionsTotal, d.Messages, err)
	}
}

func eventsAbout(evs []Event, subject string) []Event {
	var out []Event
	for _, e := range evs {
		if e.Subject == subject {
			out = append(out, e)
		}
	}
	return out
}

// Erased positions are one event per cause: topic gone and Koncierge are info, the others warn; by follows the cause
// and is absent when nothing proves it; twenty topics are listed and all counted; it is a change of the groups.
func TestErasedPositionsAreWrittenByCause(t *testing.T) {
	e, first := exactEnv(t)
	second := next(first, 30*time.Second)
	at := first.At + 5_000
	var many []RemovedTopic
	for i := range 25 {
		many = append(many, RemovedTopic{Topic: fmt.Sprintf("t%02d", i), Partitions: 2})
	}
	one := []RemovedTopic{{"orders", 3}}
	_, evs := e.ingestWith(second, &Exact{Removals: []Removal{
		{At: at, Group: "g-gone", Cause: RemovedTopicDeleted, Topics: one},
		{At: at, Group: "g-ours", Cause: RemovedKoncierge, AuditID: 7, Actor: "ana", Topics: one, Whole: true},
		{At: at, Group: "g-exp", Cause: RemovedExpired, Topics: many, AtLeast: true},
		{At: at, Group: "g-out", Cause: RemovedOutside, Topics: one},
		{At: at, Group: "g-unk", Cause: RemovedUnknown, Topics: one},
		{At: at, Group: "g-empty", Cause: RemovedUnknown},
	}})
	wantEvents(t, evs, EvOffsetsRemoved, EvOffsetsRemoved, EvOffsetsRemoved, EvOffsetsRemoved, EvOffsetsRemoved)
	type det struct {
		Cause           string
		By, Actor       string
		AuditID         int64 `json:"audit_id"`
		Topics          []map[string]any
		TopicsTotal     int  `json:"topics_total"`
		PartitionsTotal int  `json:"partitions_total"`
		AtLeast         bool `json:"at_least"`
		Whole           bool
	}
	get := func(g string) (Event, det) {
		x := eventsAbout(evs, g)
		if len(x) != 1 {
			t.Fatalf("%s: %+v", g, evs)
		}
		var d det
		if err := json.Unmarshal(x[0].Details, &d); err != nil {
			t.Fatal(err)
		}
		return x[0], d
	}
	for g, want := range map[string]struct{ sev, by string }{
		"g-gone": {SevInfo, "kafka"}, "g-ours": {SevInfo, "koncierge"}, "g-exp": {SevWarn, "kafka"},
		"g-out": {SevWarn, "outside"}, "g-unk": {SevWarn, ""},
	} {
		ev, d := get(g)
		if ev.Severity != want.sev || d.By != want.by || ev.TsHi != at {
			t.Errorf("%s: %s %+v", g, ev.Severity, d)
		}
	}
	_, d := get("g-ours")
	if d.AuditID != 7 || d.Actor != "ana" || !d.Whole || d.AtLeast || d.PartitionsTotal != 3 {
		t.Errorf("ours: %+v", d)
	}
	_, d = get("g-exp")
	if len(d.Topics) != 20 || d.TopicsTotal != 25 || d.PartitionsTotal != 50 || !d.AtLeast || d.Whole {
		t.Errorf("expired: %+v", d)
	}
	if !slices.Contains(ChangeTypes, EvOffsetsRemoved) || ChangeFamily(EvOffsetsRemoved) != FamilyGroups {
		t.Error("offsets_removed is a change of the groups")
	}
}

// Behind counts the partitions whose epoch is smaller than the history's, in the topics of the same ID read without
// error, and nothing else; a reopened history answers the same.
func TestBehindCountsTheOlderEpochsOfTheSameTopicOnly(t *testing.T) {
	e, _ := exactEnv(t) // every partition of the first reading is at epoch 1
	part := func(id, epoch int32) source.Partition { return source.Partition{ID: id, LeaderEpoch: epoch} }
	topo := &source.Topology{Topics: []source.Topic{
		{Name: "orders", ID: "id-orders", Partitions: []source.Partition{part(0, 0), part(1, 1), part(2, -1)}},
		{Name: "audit-log", ID: "another-id", Partitions: []source.Partition{part(0, 0)}},
		{Name: "clickstream", ID: "id-click", Err: "unavailable", Partitions: []source.Partition{part(0, 0)}},
		{Name: "unknown", ID: "id-x", Partitions: []source.Partition{part(0, 0)}},
	}}
	check := func(when string) {
		t.Helper()
		if n, err := e.h.Behind(e.ctx, topo); err != nil || n != 1 {
			t.Fatalf("%s: %d behind (err %v), want 1: the older epoch of orders only", when, n, err)
		}
	}
	check("before the restart")
	e.reopen()
	check("after the restart")
}
