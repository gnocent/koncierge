package diag

import (
	"testing"

	"koncierge/internal/source"
)

const minute = int64(60_000)

func TestTheCoordinationIsManualOnlyForTheSignatureOfAssign(t *testing.T) {
	m := []source.Member{{ID: "m1"}}
	for _, c := range []struct {
		name string
		g    source.Group
		want string
	}{
		{"classic, no protocol type, no member: what assign() leaves", source.Group{Name: "a", State: "Empty"}, CoordManual},
		{"the same, typed classic by ListGroups", source.Group{Name: "a", Type: "classic", State: "Empty"}, CoordManual},
		{"a coordinated group that emptied keeps its protocol type", source.Group{Name: "a", State: "Empty", ProtocolType: "consumer"}, CoordCoordinated},
		{"a group with members", source.Group{Name: "a", State: "Stable", ProtocolType: "consumer", Members: m}, CoordCoordinated},
		{"members without a protocol type is not the signature", source.Group{Name: "a", State: "Stable", Members: m}, CoordCoordinated},
		{"a group of the new protocol", source.Group{Name: "a", Type: "consumer", State: "Empty"}, CoordCoordinated},
	} {
		if got := CoordinationOf(c.g); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

func TestAdvancesKeepTheLastTwoInstants(t *testing.T) {
	var a Advances
	a.Add(10 * minute)
	a.Add(10*minute + 300) // the other partitions of the same request
	if a.Last != 10*minute+300 || a.Prev != 0 {
		t.Fatalf("one instant: %+v", a)
	}
	a.Add(20 * minute)
	a.Add(30 * minute)
	if a.Last != 30*minute || a.Prev != 20*minute {
		t.Fatalf("the last two: %+v", a)
	}
	b := Advances{Last: 25 * minute, Prev: 5 * minute}
	if m := a.Merge(b); m.Last != 30*minute || m.Prev != 25*minute {
		t.Fatalf("merged: %+v", m)
	}
	if m := (Advances{}).Merge(Advances{Last: 7 * minute}); m.Last != 7*minute || m.Prev != 0 {
		t.Fatalf("merged with nothing: %+v", m)
	}
}

func TestAdvancesKeepAThirdInstantForTheUsualInterval(t *testing.T) {
	var a Advances
	for _, at := range []int64{10 * minute, 20 * minute, 32 * minute, 40 * minute} {
		a.Add(at)
	}
	if a.Last != 40*minute || a.Prev != 32*minute || a.Third != 20*minute {
		t.Fatalf("the last three: %+v", a)
	}
	if got := a.interval(); got != 8*minute {
		t.Errorf("interval of three advances is the smaller of the last two: %d", got)
	}
	two := Advances{Last: 40 * minute, Prev: 10 * minute}
	if got := two.interval(); got != 30*minute {
		t.Errorf("interval of two advances: %d", got)
	}
	m := Advances{Last: 30 * minute, Prev: 20 * minute, Third: 10 * minute}.Merge(Advances{Last: 25 * minute, Prev: 5 * minute})
	if m.Last != 30*minute || m.Prev != 25*minute || m.Third != 20*minute {
		t.Errorf("merged: %+v", m)
	}
}

func TestJudgeActivity(t *testing.T) {
	now := 100 * minute
	cases := []struct {
		name string
		a    Advances
		lag  int64
		want string
	}{
		{"two advances, the last one a minute ago", Advances{Last: now - minute, Prev: now - 2*minute}, 50, ActivityActive},
		{"nothing seen is not inactive: it is unknown", Advances{}, 50, ActivityUnknown},
		{"a reset is one instant: unknown, however old", Advances{Last: now - 60*minute}, 50, ActivityUnknown},
		{"two advances, the last 6 minutes ago, 30 s apart: stopped", Advances{Last: now - 6*minute, Prev: now - 6*minute - 30_000}, 50, ActivityInactive},
		{"every 10 minutes, 12 minutes after the last: active between two commits", Advances{Last: now - 12*minute, Prev: now - 22*minute}, 50, ActivityActive},
		{"every 10 minutes, 21 minutes after the last", Advances{Last: now - 21*minute, Prev: now - 31*minute}, 50, ActivityInactive},
		// A reset made outside Koncierge looks like a commit: a consumer that committed every 5 s and
		// stopped an hour before it has two advances far apart, and a third close to the second.
		{"a reset outside Koncierge after an hour of stop: active 4 minutes", Advances{Last: now - 4*minute, Prev: now - 64*minute, Third: now - 64*minute - 5000}, 50, ActivityActive},
		{"a reset outside Koncierge after an hour of stop: stopped again after 6 minutes", Advances{Last: now - 6*minute, Prev: now - 66*minute, Third: now - 66*minute - 5000}, 50, ActivityInactive},
		{"every 10 minutes, three advances, 12 minutes after the last", Advances{Last: now - 12*minute, Prev: now - 22*minute, Third: now - 32*minute}, 50, ActivityActive},
		{"every 10 minutes, three advances, 21 minutes after the last", Advances{Last: now - 21*minute, Prev: now - 31*minute, Third: now - 41*minute}, 50, ActivityInactive},
		{"a Flink at 10 then 12 minutes, 18 minutes after the last: active", Advances{Last: now - 18*minute, Prev: now - 30*minute, Third: now - 40*minute}, 50, ActivityActive},
		{"a lag of zero is active whatever the commits", Advances{}, 0, ActivityActive},
	}
	for _, c := range cases {
		if got := Judge(c.a, c.lag, now, SourceStream); got.State != c.want || got.Source != SourceStream || got.LastAdvance != c.a.Last {
			t.Errorf("%s: %+v, want %s", c.name, got, c.want)
		}
	}
}

// A manual group is stopped with lag until its commits say it runs; a coordinated group whose members
// are gone is stopped whatever Manual says.
func TestAManualGroupIsReadOnlyWhenItsCommitsMove(t *testing.T) {
	topo := &source.Topology{Groups: []source.Group{
		{Name: "assign-app", State: "Empty"},
		{Name: "gone", State: "Empty", ProtocolType: "consumer"},
	}}
	age := &Behind{Lo: 20_000, Hi: 20_000, Est: 20_000}
	lags := []GroupLag{
		{Group: "assign-app", Topic: "t", Lag: 100, Rate: 5, Behind: age},
		{Group: "gone", Topic: "t", Lag: 100, Rate: 5, Behind: age},
	}
	stopped := func(in Input) map[string]bool {
		return itemNames(byKind(groups(in), KindStoppedWithLag))
	}
	in := Input{Topology: topo, Lags: lags}
	if got := stopped(in); !got["assign-app"] || !got["gone"] {
		t.Fatalf("without a judgement (v14): %v", got)
	}
	for _, state := range []string{ActivityUnknown, ActivityInactive} {
		in.Manual = map[string]Activity{"assign-app": {State: state}, "gone": {State: ActivityActive}}
		if got := stopped(in); !got["assign-app"] || !got["gone"] {
			t.Fatalf("%s keeps the problem, and Manual means nothing for a coordinated group: %v", state, got)
		}
	}
	in.Manual = map[string]Activity{"assign-app": {State: ActivityActive}}
	if got := stopped(in); got["assign-app"] || !got["gone"] {
		t.Fatalf("active: no problem for it, the other stays: %v", got)
	}
	// The judgement of the pair follows: read, not stopped.
	for _, g := range GroupTopics(in, "assign-app") {
		if g.Health == StateBad || g.Delay == nil {
			t.Errorf("an active manual group is judged on its rate, not as stopped: %+v", g)
		}
	}
	if st := GroupStates(in); st["assign-app"] == StateBad || st["gone"] != StateWarn {
		t.Errorf("states: %v", st)
	}
}

// A lag whose ends are not all known says nothing: the group is judged on its advances alone.
func TestJudgeAnUnknownLagIsNoActivity(t *testing.T) {
	now := int64(10_000_000)
	if got := Judge(Advances{}, LagUnknown, now, SourceCaptures); got.State != ActivityUnknown {
		t.Errorf("no advance: %+v", got)
	}
	if got := Judge(Advances{Last: now - 1000, Prev: now - 6000}, LagUnknown, now, SourceCaptures); got.State != ActivityActive {
		t.Errorf("it moves: %+v", got)
	}
	if got := Judge(Advances{Last: now - 3600_000, Prev: now - 3606_000}, LagUnknown, now, SourceCaptures); got.State != ActivityInactive {
		t.Errorf("it stopped: %+v", got)
	}
}

// A group that was not described (its description failed or was refused) is not known to be
// manual: only a described group with no protocol type and no member is.
func TestAGroupNotDescribedIsNotManual(t *testing.T) {
	if got := CoordinationOf(source.Group{Name: "g", State: "Empty"}); got != CoordManual {
		t.Errorf("described, empty: %s", got)
	}
	if got := CoordinationOf(source.Group{Name: "g", State: "Empty", Undescribed: true}); got != CoordCoordinated {
		t.Errorf("not described: %s", got)
	}
}

// The judgement of every group is carried (Input.Activity), the API still says it of the manual ones only.
func TestTheJudgementOfACoordinatedGroupIsCarriedAndNotShown(t *testing.T) {
	g := source.Group{Name: "app", State: "Stable", ProtocolType: "consumer", Members: []source.Member{{ID: "m"}}}
	in := Input{Topology: &source.Topology{Groups: []source.Group{g}}, Activity: map[string]Activity{"app": {State: ActivityInactive, Source: SourceStream, LastAdvance: 5}}}
	// Only the date of its last advance is said (the column of the list), not a judgement.
	if j := in.JudgementOf(&g); j != (Judgement{LastAdvance: 5}) {
		t.Fatalf("a coordinated group says nothing of its coordination but its last advance: %+v", j)
	}
	if in.reads("app") != true {
		t.Error("its members read it, whatever its commits")
	}
}

// A group in good order whose few dozen messages of lag sit on one partition has no hot partition.
func TestASmallLagMakesNoHotPartition(t *testing.T) {
	if (Hot{Counted: 6, Lag: 40, Total: 50}).Applies() {
		t.Error("40 of 50 messages make a hot partition")
	}
	if !(Hot{Counted: 6, Lag: 38200, Total: 41900}).Applies() {
		t.Error("38 200 of 41 900 messages make no hot partition")
	}
}
