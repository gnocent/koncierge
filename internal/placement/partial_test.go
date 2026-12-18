package placement

import (
	"math/rand"
	"slices"
	"testing"
)

// A rebalance that stops at the ceiling of partitions says so; the one that does not, does not; Rebalance is the same plan as
// RebalanceScoped at the ceiling it has always had.
func TestRebalanceScopedSaysThePlanIsPartial(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	brokers := bank(3)
	parts := random(r, brokers, 3000, 0.34)
	c := Cluster{Brokers: slices.Clone(brokers), Partitions: parts}
	all, _ := Rebalance(c)
	if len(all) <= 10 {
		t.Fatalf("control: the plan moves %d partitions", len(all))
	}
	same, _, partial := RebalanceScoped(c, MostData)
	if partial || len(same) != len(all) {
		t.Errorf("at the usual ceiling: %d moves, partial %v, want %d", len(same), partial, len(all))
	}
	few, _, partial := RebalanceScoped(c, 10)
	if !partial || len(few) == 0 || len(few) >= len(all) {
		t.Errorf("at 10: %d moves, partial %v (the whole plan is %d)", len(few), partial, len(all))
	}
	// The balanced cluster needs nothing: a ceiling of 10 is not reached.
	done := Cluster{Brokers: slices.Clone(brokers), Partitions: slices.Clone(parts)}
	for _, m := range all {
		for i := range done.Partitions {
			if done.Partitions[i].Topic == m.Topic && done.Partitions[i].ID == m.Partition {
				done.Partitions[i].Replicas = m.To
			}
		}
	}
	if _, _, partial := RebalanceScoped(done, 10); partial {
		t.Errorf("a plan that needs nothing is said partial")
	}
}

// RuleBroken counts, among the partitions selected, those that hold all their copies in one rack, and leaves the others and what moves.
func TestRuleBrokenCountsTheSelectedPartitionsThatBreakTheRule(t *testing.T) {
	brokers := bank(1)
	good := Partition{Topic: "a", ID: 0, Replicas: []int32{1, 5, 9}, Leader: 1, Size: 10}
	bad := Partition{Topic: "b", ID: 0, Replicas: []int32{1, 2, 3}, Leader: 1, Size: 10} // three copies in the rack dc0
	moving := Partition{Topic: "c", ID: 0, Replicas: []int32{1, 2, 3}, Leader: 1, Size: 10, Moving: true}
	c := Cluster{Brokers: brokers, Partitions: []Partition{good, bad, moving}}
	if got := RuleBroken(c, func(Partition) bool { return true }); got != 1 {
		t.Errorf("all: %d", got)
	}
	if got := RuleBroken(c, func(p Partition) bool { return p.Topic == "a" }); got != 0 {
		t.Errorf("the good one: %d", got)
	}
	if got := RuleBroken(c, func(p Partition) bool { return p.Topic != "b" }); got != 0 {
		t.Errorf("without the bad one: %d", got)
	}
}

// A plan that ends exactly at the ceiling, with nothing more asked, is not partial; one partition short of it, it is. The smallest
// ceiling that gives the whole plan is found by halving: it is where the plan stops being a part.
func TestRebalanceScopedAtExactlyTheCeilingIsNotPartial(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	brokers := bank(3)
	c := Cluster{Brokers: slices.Clone(brokers), Partitions: random(r, brokers, 3000, 0.34)}
	all, _ := Rebalance(c)
	if len(all) <= 10 {
		t.Fatalf("control: the plan moves %d partitions", len(all))
	}
	low, high := 1, len(all) // partial at low, whole at high
	if _, _, partial := RebalanceScoped(c, high); partial {
		t.Fatalf("a ceiling of the size of the plan says it partial")
	}
	for high-low > 1 {
		mid := (low + high) / 2
		if _, _, partial := RebalanceScoped(c, mid); partial {
			low = mid
		} else {
			high = mid
		}
	}
	exact, _, partial := RebalanceScoped(c, high)
	if partial || len(exact) != len(all) {
		t.Errorf("at the ceiling that just suffices (%d): %d moves of %d, partial %v", high, len(exact), len(all), partial)
	}
	short, _, partial := RebalanceScoped(c, high-1)
	if !partial {
		t.Errorf("one partition short (%d): %d moves of %d, partial %v", high-1, len(short), len(all), partial)
	}
}

// RuleBrokenParts gives the partitions that RuleBroken counts, each with its reason: a rack, a host, a lost broker.
func TestRuleBrokenPartsSaysWhyEachPartitionBreaksTheRule(t *testing.T) {
	brokers := bank(2)
	c := Cluster{Brokers: brokers, Partitions: []Partition{
		{Topic: "good", ID: 0, Replicas: []int32{1, 9, 17}, Leader: 1, Size: 10},
		{Topic: "rack", ID: 0, Replicas: []int32{1, 5, 9}, Leader: 1, Size: 10},
		{Topic: "host", ID: 0, Replicas: []int32{1, 2, 9, 13, 17, 21}, Leader: 1, Size: 10},
		{Topic: "lost", ID: 0, Replicas: []int32{1, 9, 99}, Leader: 1, Size: 10},
		{Topic: "moving", ID: 0, Replicas: []int32{1, 2, 3}, Leader: 1, Size: 10, Moving: true},
	}}
	all := func(Partition) bool { return true }
	got := map[string]string{}
	for _, b := range RuleBrokenParts(c, all) {
		got[b.Topic] = b.Why
	}
	want := map[string]string{"rack": "rack", "host": "host", "lost": "lost"}
	if len(got) != len(want) || got["rack"] != "rack" || got["host"] != "host" || got["lost"] != "lost" {
		t.Errorf("reasons: %v, want %v", got, want)
	}
	if n := RuleBroken(c, all); n != len(got) {
		t.Errorf("RuleBroken counts %d, the parts are %d", n, len(got))
	}
	if only := RuleBrokenParts(c, func(p Partition) bool { return p.Topic == "good" }); len(only) != 0 {
		t.Errorf("the good topic: %v", only)
	}
}

// A plan whose computation hits its budget says so, with a reason of its own; with the usual budget the plan is the same.
func TestRebalanceWhySaysTheBudgetWasReached(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	brokers := bank(3)
	c := Cluster{Brokers: slices.Clone(brokers), Partitions: random(r, brokers, 3000, 0.34)}
	all, _, why := RebalanceWhy(c, MostData)
	if why != "" || len(all) <= 10 {
		t.Fatalf("control: %d moves, partial %q", len(all), why)
	}
	defer func(was int) { levelBudget = was }(levelBudget)
	levelBudget = 50
	few, _, why := RebalanceWhy(c, MostData)
	if why != PartialBudget || len(few) >= len(all) {
		t.Errorf("budget of 50: %d moves, partial %q (the whole plan is %d)", len(few), why, len(all))
	}
	levelBudget = chainBudget
	same, _, why := RebalanceWhy(c, MostData)
	if why != "" || len(same) != len(all) {
		t.Errorf("usual budget: %d moves, partial %q, want %d", len(same), why, len(all))
	}
}

// A plan already leveled is not partial for a budget that runs out: the budget is spent only on a gap that asks for a move.
func TestRebalanceWhyALeveledPlanIsNotPartialForAnEmptyBudget(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	brokers := bank(3)
	c := Cluster{Brokers: slices.Clone(brokers), Partitions: random(r, brokers, 3000, 0.34)}
	all, _ := Rebalance(c)
	for _, m := range all {
		for i := range c.Partitions {
			if c.Partitions[i].Topic == m.Topic && c.Partitions[i].ID == m.Partition {
				c.Partitions[i].Replicas = m.To
			}
		}
	}
	defer func(was int) { levelBudget = was }(levelBudget)
	levelBudget = 0
	if _, _, why := RebalanceWhy(c, MostData); why != "" {
		t.Errorf("a leveled cluster with no budget left: partial %q", why)
	}
}

// At the ceiling the reason is the ceiling, whatever the budget: the check that more is asked may run the budget out, and the
// plan that reached its ceiling does not say it ran out of budget.
func TestRebalanceWhyAtTheCeilingTheReasonStaysTheCeiling(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	brokers := bank(3)
	c := Cluster{Brokers: slices.Clone(brokers), Partitions: random(r, brokers, 3000, 0.34)}
	defer func(was int) { levelBudget = was }(levelBudget)
	const limit = 10
	capped, _, why := RebalanceWhy(c, limit)
	if why != PartialCeiling {
		t.Fatalf("control: reason %q at the ceiling of %d", why, limit)
	}
	seen := 0
	for b := 0; b <= 400; b++ {
		levelBudget = b
		moves, _, why := RebalanceWhy(c, limit)
		if slices.EqualFunc(moves, capped, func(a, b Move) bool {
			return a.Topic == b.Topic && a.Partition == b.Partition && slices.Equal(a.To, b.To)
		}) {
			seen++
			if why != PartialCeiling {
				t.Fatalf("budget %d: the plan reaches its ceiling (%d moves), reason %q", b, len(moves), why)
			}
		}
	}
	if seen == 0 {
		t.Fatal("no budget reaches the ceiling: the test sees nothing")
	}
}
