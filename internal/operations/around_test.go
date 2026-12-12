package operations

import (
	"slices"
	"testing"

	"koncierge/internal/config"
)

func TestAroundPlacesCoverTheJournalTypes(t *testing.T) {
	for _, ty := range config.EventTypes {
		p, ok := aroundPlaces[ty]
		if !ok {
			t.Errorf("type %q has no place in aroundPlaces", ty)
		}
		if p.Where == placeLeft && p.Why == "" {
			t.Errorf("type %q left out without a reason", ty)
		}
	}
	for ty := range aroundPlaces {
		if !slices.Contains(config.EventTypes, ty) {
			t.Errorf("aroundPlaces holds %q, not a type of the journal", ty)
		}
	}
	for _, ty := range restOrder {
		if aroundPlaces[ty].Where != placeRest {
			t.Errorf("%q in restOrder but not placed there", ty)
		}
	}
	for ty, p := range aroundPlaces {
		if p.Where == placeRest && !slices.Contains(restOrder, ty) {
			t.Errorf("%q placed in the rest but not in restOrder", ty)
		}
	}
}

func lineOf(ls []Line, key string) (Line, bool) {
	for _, l := range ls {
		if l.Key == key {
			return l, true
		}
	}
	return Line{}, false
}

func TestAroundRestartsCountOnce(t *testing.T) {
	in := AroundInput{Brokers: []int32{1, 2}, Margin: 60_000, Counts: map[string]int{}, BrokerEvents: []BrokerEvent{
		// broker 1: left, joined and restarted for the same departure: one restart
		{Type: "broker_left", Broker: 1, Ts: 1000_000}, {Type: "broker_joined", Broker: 1, Ts: 1045_000},
		{Type: "broker_restarted", Broker: 1, Ts: 1045_000, DownMs: 45_000},
		// broker 2: left and joined, no restarted: one restart by the pair
		{Type: "broker_left", Broker: 2, Ts: 2000_000}, {Type: "broker_joined", Broker: 2, Ts: 2030_000},
		// broker 3 (outside): left, never back
		{Type: "broker_left", Broker: 3, Ts: 3000_000},
		// broker 2 again: left and not back
		{Type: "broker_left", Broker: 2, Ts: 4000_000},
	}}
	a := BuildAround(in)
	if l, _ := lineOf(a.Grouped, "restarted"); l.Count != 2 || !slices.Equal(l.Brokers, []int32{1, 2}) {
		t.Errorf("restarted: %+v", a.Grouped)
	}
	if l, ok := lineOf(a.Grouped, "left_not_back"); !ok || l.Count != 1 || l.Brokers[0] != 2 {
		t.Errorf("left_not_back: %+v", a.Grouped)
	}
	if l, ok := lineOf(a.Rest, "outside_left_not_back"); !ok || l.Brokers[0] != 3 {
		t.Errorf("outside: %+v", a.Rest)
	}
	if _, ok := lineOf(a.Grouped, "joined_alone"); ok {
		t.Errorf("a joined absorbed or paired counted alone: %+v", a.Grouped)
	}
}

func TestAroundHeadMissingAndLimit(t *testing.T) {
	counts := map[string]int{"partition_offline": 2, "leader_changed": 7, "collection_gap": 1}
	for _, ty := range restOrder {
		counts[ty] = 1
	}
	a := BuildAround(AroundInput{Counts: counts, Rebalanced: Rebalanced{Groups: 2, Times: 5, Names: []string{"g1", "g2"}}})
	if len(a.Head) != 1 || a.Head[0].Key != "partition_offline" {
		t.Errorf("head: %+v", a.Head)
	}
	if l, _ := lineOf(a.Grouped, "leader_changed"); l.Count != 7 {
		t.Errorf("grouped: %+v", a.Grouped)
	}
	if len(a.Rest) != RestLimit || a.RestMore != len(restOrder)-RestLimit {
		t.Errorf("rest %d more %d of %d", len(a.Rest), a.RestMore, len(restOrder))
	}
	if l, _ := lineOf(a.Rest, "group_rebalanced"); l.Count != 5 || l.Groups != 2 {
		t.Errorf("rebalanced: %+v", a.Rest)
	}
	// a gap (or a failed capture) is told by Gaps; Missing is only a history that was not read
	if a.Missing {
		t.Error("collection_gap alone must not say that the history is unreadable")
	}
	if g := BuildAround(AroundInput{Gaps: []Gap{{Type: "capture_failed", From: 1, To: 2}}}); g.Missing || len(g.Gaps) != 1 {
		t.Errorf("capture_failed alone: %+v", g)
	}
	if !BuildAround(AroundInput{Missing: true}).Missing {
		t.Error("a history not read must say Missing")
	}
}

// With a pace of 10 min the margin is 10 min: a return 5 min after its restart is the same restart; with the margin of a minute it
// would count twice (a restart and a return alone).
func TestAroundMarginFollowsTheSlowPace(t *testing.T) {
	evs := []BrokerEvent{
		{Type: "broker_left", Broker: 1, Ts: 1000_000},
		{Type: "broker_restarted", Broker: 1, Ts: 1000_000 + 120_000, DownMs: 120_000},
		{Type: "broker_joined", Broker: 1, Ts: 1000_000 + 300_000}, // 5 min after the departure
	}
	slow := BuildAround(AroundInput{Brokers: []int32{1}, Margin: 600_000, Counts: map[string]int{}, BrokerEvents: evs})
	if l, _ := lineOf(slow.Grouped, "restarted"); l.Count != 1 {
		t.Errorf("slow pace: %+v", slow.Grouped)
	}
	if _, ok := lineOf(slow.Grouped, "joined_alone"); ok {
		t.Errorf("slow pace: a return alone: %+v", slow.Grouped)
	}
	fast := BuildAround(AroundInput{Brokers: []int32{1}, Margin: 60_000, Counts: map[string]int{}, BrokerEvents: evs})
	if _, ok := lineOf(fast.Grouped, "joined_alone"); !ok {
		t.Errorf("a minute of margin does not absorb a return 3 min late: %+v", fast.Grouped)
	}
}
