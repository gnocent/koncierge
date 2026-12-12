package diag

import (
	"testing"

	"koncierge/internal/source"
)

// stuckInput: a group "app" with a member that holds the partitions of "orders", a lag that does not
// move (not growing) and the judgement the collector would give.
func stuckInput(parts int, frozen int, a Activity) Input {
	assigned := make([]int32, parts)
	for i := range assigned {
		assigned[i] = int32(i)
	}
	a.Source, a.Window = SourceStream, activeFloor
	for i := 0; i < frozen; i++ {
		p := int32(i)
		a.Stalled = append(a.Stalled, Stall{Topic: "orders", Partition: &p, Since: int64(1000 + 10*i)})
	}
	a.StalledTotal = frozen
	return Input{
		Topology: &source.Topology{
			Topics: []source.Topic{{Name: "orders", Partitions: make([]source.Partition, parts)}},
			Groups: []source.Group{{Name: "app", Type: "classic", ProtocolType: "consumer", State: "Stable",
				Members: []source.Member{{ID: "m", Assigned: map[string][]int32{"orders": assigned}}}}},
		},
		Lags:     []GroupLag{{Group: "app", Topic: "orders", Lag: 500}},
		Ends:     map[string]int64{"orders": 1000},
		Activity: map[string]Activity{"app": a},
	}
}

// The same offset committed again by a group with members, the lag constant: stuck, with no
// production to wait for and no growing lag.
func TestGroupStuckWhenTheOffsetIsRecommitted(t *testing.T) {
	in := stuckInput(3, 3, Activity{State: ActivityActive, LastAdvance: 900})
	issues := Issues(in)
	iss := byKind(issues, KindGroupStuck)
	if iss == nil {
		t.Fatalf("no group_stuck: %+v", issues)
	}
	if len(iss.Items) != 1 || iss.Items[0].Name != "app" || iss.Items[0].Value != 500 || iss.Items[0].Stalled != 3 || iss.Items[0].Of != 3 {
		t.Errorf("items: %+v", iss.Items)
	}
	if iss.Since != 1000 || iss.Items[0].Since != 1000 || iss.Counts.Partitions != 3 || iss.Counts.Lag != 500 {
		t.Errorf("figures: since %d, counts %+v, item %+v", iss.Since, iss.Counts, iss.Items[0])
	}
	if iss.Severity != Warn || ItemsOf(KindGroupStuck) != ItemsGroups {
		t.Errorf("severity %s, items of %q", iss.Severity, ItemsOf(KindGroupStuck))
	}
	// Nothing moves at all (inactive judgement): still stuck, the group has members.
	in = stuckInput(3, 3, Activity{State: ActivityInactive, LastAdvance: 10})
	if byKind(Issues(in), KindGroupStuck) == nil {
		t.Error("an inactive judgement with members and frozen partitions is stuck")
	}
}

// A slow group moves and its lag grows: growing_lag, not stuck.
func TestSlowGroupIsGrowingNotStuck(t *testing.T) {
	in := stuckInput(3, 0, Activity{State: ActivityActive, LastAdvance: 900})
	in.Lags[0].Growing, in.Lags[0].Since = true, 800
	issues := Issues(in)
	if iss := byKind(issues, KindGroupStuck); iss != nil {
		t.Errorf("a slow group is not stuck: %+v", iss)
	}
	if iss := byKind(issues, KindGrowingLag); iss == nil || !itemNames(iss)["app"] {
		t.Errorf("growing_lag expected: %+v", issues)
	}
}

// 4 partitions of 6 frozen, the others move and the lag grows: stuck, and the group leaves growing_lag,
// which keeps the groups that are only slow.
func TestPartiallyFrozenGroupIsStuckAndLeavesGrowingLag(t *testing.T) {
	in := stuckInput(6, 4, Activity{State: ActivityActive, LastAdvance: 900})
	in.Lags[0].Growing, in.Lags[0].Since = true, 800
	in.Topology.Groups = append(in.Topology.Groups, source.Group{Name: "slow", Type: "classic", ProtocolType: "consumer", State: "Stable",
		Members: []source.Member{{ID: "s", Assigned: map[string][]int32{"orders": {0}}}}})
	in.Lags = append(in.Lags, GroupLag{Group: "slow", Topic: "orders", Lag: 70, Growing: true, Since: 900})
	in.Activity["slow"] = Activity{State: ActivityActive, Source: SourceStream, Window: activeFloor}
	issues := Issues(in)
	iss := byKind(issues, KindGroupStuck)
	if iss == nil || len(iss.Items) != 1 || iss.Items[0].Stalled != 4 || iss.Items[0].Of != 6 {
		t.Fatalf("4 of 6 expected: %+v", iss)
	}
	grow := byKind(issues, KindGrowingLag)
	if grow == nil || itemNames(grow)["app"] || !itemNames(grow)["slow"] || grow.Since != 900 {
		t.Errorf("growing_lag keeps slow alone, and its date: %+v", grow)
	}
}

// A group whose judgement is unknown (fewer than two advances seen) is not said stuck.
func TestUnknownJudgementRaisesNothing(t *testing.T) {
	in := stuckInput(3, 3, Activity{State: ActivityUnknown})
	in.Lags[0].Growing = true
	issues := Issues(in)
	if iss := byKind(issues, KindGroupStuck); iss != nil {
		t.Errorf("unknown: %+v", iss)
	}
	if iss := byKind(issues, KindGrowingLag); iss == nil {
		t.Error("unknown: the group stays in growing_lag")
	}
}

// Without member, a group is stopped, not stuck.
func TestGroupWithoutMemberIsStoppedNotStuck(t *testing.T) {
	in := stuckInput(3, 3, Activity{State: ActivityInactive, LastAdvance: 10})
	in.Topology.Groups[0].Members = nil
	issues := Issues(in)
	if iss := byKind(issues, KindGroupStuck); iss != nil {
		t.Errorf("no member: %+v", iss)
	}
	if iss := byKind(issues, KindStoppedWithLag); iss == nil || !itemNames(iss)["app"] {
		t.Errorf("stopped_with_lag expected: %+v", issues)
	}
}

// From the captures the unit is the topic: one frozen topic of two.
func TestStuckFromCapturesCountsTopics(t *testing.T) {
	in := stuckInput(3, 0, Activity{State: ActivityActive, LastAdvance: 900})
	in.Topology.Groups[0].Members[0].Assigned["audit"] = []int32{0, 1}
	a := in.Activity["app"]
	a.Source, a.Stalled, a.StalledTotal = SourceCaptures, []Stall{{Topic: "orders", Since: 500}}, 1
	in.Activity["app"] = a
	iss := byKind(Issues(in), KindGroupStuck)
	if iss == nil || iss.Items[0].Stalled != 1 || iss.Items[0].Of != 2 || iss.Since != 500 {
		t.Errorf("1 topic of 2: %+v", iss)
	}
}
