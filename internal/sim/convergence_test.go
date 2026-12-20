package sim

import (
	"reflect"
	"slices"
	"testing"
	"time"
)

// The preset convergence starts stable (three members at the epoch N-1 on their target), then, once the fourth member has
// arrived, holds the scene of a broker at any date: two members up to date on their target, one behind that is reported to
// hold only what it keeps, one arrived that waits for the partition the third must give up; and a second group with all
// members up to date.
func TestConvergenceScene(t *testing.T) {
	c, clk := preset(t, "convergence")
	before := read(t, c).Group("orders-enrichment")
	if before == nil || len(before.Members) != 3 || before.Epoch != convergenceEpoch-1 || before.AssignmentEpoch != before.Epoch {
		t.Fatalf("before the arrival: %+v", before)
	}
	var held []int32
	for i, m := range before.Members {
		if *m.MemberEpoch != before.Epoch || len(m.Assigned["orders"]) != 2 || !reflect.DeepEqual(m.Assigned, *m.Target) {
			t.Errorf("before: member %d: epoch %d, holds %v, target %v", i, *m.MemberEpoch, m.Assigned, *m.Target)
		}
		held = append(held, m.Assigned["orders"]...)
	}
	slices.Sort(held)
	if !reflect.DeepEqual(held, []int32{0, 1, 2, 3, 4, 5}) {
		t.Errorf("before: the members hold %v, want the six partitions", held)
	}
	clk.Advance(convergenceArrival)
	for round := range 2 {
		if round == 1 {
			clk.Advance(10 * time.Minute)
		}
		topo := read(t, c)
		g := topo.Group("orders-enrichment")
		if g == nil || g.Type != "consumer" || len(g.Members) != 4 || g.Epoch != convergenceEpoch || g.AssignmentEpoch != convergenceEpoch {
			t.Fatalf("round %d: group %+v", round, g)
		}
		for i, m := range g.Members {
			if m.MemberEpoch == nil || m.Target == nil {
				t.Fatalf("round %d: member %d has no epoch or target", round, i)
			}
		}
		for _, i := range []int{0, 1} {
			m := g.Members[i]
			if *m.MemberEpoch != g.Epoch || len(m.Assigned) == 0 || !reflect.DeepEqual(m.Assigned, *m.Target) {
				t.Errorf("round %d: member %d: epoch %d, holds %v, target %v", round, i, *m.MemberEpoch, m.Assigned, *m.Target)
			}
		}
		// The third is behind and, as a broker reports it, holds only what it keeps: its target.
		late, fresh := g.Members[2], g.Members[3]
		if *late.MemberEpoch != g.Epoch-1 || len(late.Assigned["orders"]) != 1 || !reflect.DeepEqual(late.Assigned, *late.Target) {
			t.Errorf("round %d: late member: epoch %d, holds %v, target %v", round, *late.MemberEpoch, late.Assigned, *late.Target)
		}
		if *fresh.MemberEpoch != g.Epoch || len(fresh.Assigned) != 0 || len((*fresh.Target)["orders"]) != 1 {
			t.Errorf("round %d: new member: epoch %d, holds %v, target %v", round, *fresh.MemberEpoch, fresh.Assigned, *fresh.Target)
		}
		// What the new member waits for is what the late one held before: its own partition is the one it keeps.
		was := map[int32]bool{}
		for _, m := range before.Members {
			if m.ID == late.ID {
				for _, p := range m.Assigned["orders"] {
					was[p] = true
				}
			}
		}
		for _, p := range late.Assigned["orders"] {
			delete(was, p)
		}
		if len(was) != 1 || !was[(*fresh.Target)["orders"][0]] {
			t.Errorf("round %d: to give up %v, awaited %v", round, was, *fresh.Target)
		}
		st := topo.Group("payments-ledger-sync")
		if st == nil || st.Type != "consumer" || len(st.Members) != 3 {
			t.Fatalf("round %d: stable group %+v", round, st)
		}
		for i, m := range st.Members {
			if *m.MemberEpoch != st.Epoch || !reflect.DeepEqual(m.Assigned, *m.Target) {
				t.Errorf("round %d: stable member %d: epoch %d of %d, holds %v, target %v", round, i, *m.MemberEpoch, st.Epoch, m.Assigned, *m.Target)
			}
		}
	}
}

// The preset kafka4 does not hold the scene: its groups of the consumer protocol are not frozen.
func TestConvergenceLeavesKafka4Alone(t *testing.T) {
	c, _ := preset(t, "kafka4")
	topo := read(t, c)
	for _, g := range topo.Groups {
		if g.Name == "orders-enrichment" || g.Name == "payments-ledger-sync" {
			t.Errorf("kafka4 has the group %s", g.Name)
		}
		if g.Type == "consumer" && g.Epoch == convergenceEpoch {
			t.Errorf("kafka4: %s at the epoch of the scene", g.Name)
		}
	}
}
