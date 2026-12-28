package sim

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/offsetstream"
	"koncierge/internal/source"
)

func stormCluster(t *testing.T) (*Cluster, *clock.Manual, *OffsetStream) {
	t.Helper()
	clk := clock.NewManual(agentStart)
	c, err := New("storm", clk)
	if err != nil {
		t.Fatal(err)
	}
	return c, clk, c.OffsetStream()
}

func rebalancesOf(s *OffsetStream, group string) []offsetstream.Rebalance {
	gi, _ := s.Group(group)
	return gi.Rebalances
}

// A member that leaves and comes back every 2 minutes is two rebalances each time, each as long as the
// group says, by the same member (a static one), and the groups that do not loop stay calm.
func TestAMemberThatLeavesAndComesBackRebalancesTheGroupInALoop(t *testing.T) {
	_, clk, s := stormCluster(t)
	clk.Advance(11 * time.Minute) // the sixth turn leaves at 12
	rb := rebalancesOf(s, "stock-reservations")
	if len(rb) != 10 {
		t.Fatalf("%d rebalances in 10 minutes, want 5 cycles of 2", len(rb))
	}
	for i, r := range rb {
		if r.Duration != 48*time.Second {
			t.Errorf("rebalance %d lasts %s, want 48s", i, r.Duration)
		}
		want := agentStart.Add(2*time.Minute*time.Duration(i/2+1) + 48*time.Second*time.Duration(i%2))
		if !r.At.Equal(want) {
			t.Errorf("rebalance %d at %s, want %s", i, r.At.Format(time.TimeOnly), want.Format(time.TimeOnly))
		}
		if i%2 == 0 && (len(r.Left) != 1 || len(r.Joined) != 0 || r.Members != 2) || i%2 == 1 && (len(r.Joined) != 1 || len(r.Left) != 0 || r.Members != 3) {
			t.Errorf("rebalance %d: joined %v left %v, %d members", i, r.Joined, r.Left, r.Members)
		}
		moved := append(slices.Clone(r.Left), r.Joined...)
		if len(moved) != 1 || moved[0].ID != rb[0].Left[0].ID {
			t.Errorf("rebalance %d: moved %v, want always %s", i, moved, rb[0].Left[0].ID)
		}
	}
	if rb := rebalancesOf(s, "billing"); len(rb) != 0 {
		t.Errorf("billing rebalanced %d times", len(rb))
	}
	// Whatever the readings in between: the same history.
	c2, clk2, s2 := stormCluster(t)
	for range 22 {
		clk2.Advance(30 * time.Second)
		c2.Offsets(t.Context(), nil, nil)
	}
	if got := len(rebalancesOf(s2, "stock-reservations")); got != 10 {
		t.Errorf("%d rebalances when read every 30 s", got)
	}
}

// A group of the consumer protocol shows its epoch in the readings of the groups, 2 more for each time
// its member restarts; the stream tells nothing of it.
func TestTheEpochOfAConsumerProtocolGroupRisesByTwoPerRestart(t *testing.T) {
	c, clk, s := stormCluster(t)
	g := groupOf(read(t, c), "fraud-scorer-v2")
	if g.Type != "consumer" || g.Epoch != 1 || g.State != "Stable" || len(g.Members) != 2 {
		t.Fatalf("at the start: %+v", g)
	}
	if other := groupOf(read(t, c), "stock-reservations"); other.Type != "classic" || other.Epoch != 0 {
		t.Errorf("a classic group: type %q epoch %d", other.Type, other.Epoch)
	}
	clk.Advance(5*time.Minute + 10*time.Second)
	if g := groupOf(read(t, c), "fraud-scorer-v2"); g.Epoch != 11 {
		t.Errorf("epoch %d after five restarts, want 11", g.Epoch)
	}
	if rb := rebalancesOf(s, "fraud-scorer-v2"); len(rb) != 0 {
		t.Errorf("the stream tells %d rebalances of a group of the consumer protocol", len(rb))
	}
}

// The duration of the rebalances can be changed, and the loop stopped, with the member back first.
func TestTheDurationAndTheLoopCanBeChanged(t *testing.T) {
	c, clk, s := stormCluster(t)
	if err := c.SetRebalanceTook("billing", 6*time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := c.SetGroupMembers("billing", 3); err != nil {
		t.Fatal(err)
	}
	if rb := rebalancesOf(s, "billing"); len(rb) != 1 || rb[0].Duration != 6*time.Minute {
		t.Fatalf("billing: %+v, want one of 6 minutes", rb)
	}
	// An ordinary group keeps 3 s.
	if err := c.SetGroupMembers("analytics", 2); err != nil {
		t.Fatal(err)
	}
	if rb := rebalancesOf(s, "analytics"); len(rb) != 1 || rb[0].Duration != 3*time.Second {
		t.Errorf("analytics: %+v, want one of 3 s", rb)
	}
	// Stopped in the middle of a turn (the member is away): it comes back, and nothing follows.
	clk.Advance(2*time.Minute + 10*time.Second)
	if err := c.SetRebalanceLoop("stock-reservations", 0); err != nil {
		t.Fatal(err)
	}
	n := len(rebalancesOf(s, "stock-reservations"))
	if n != 2 || len(rebalancesOf(s, "stock-reservations")[1].Joined) != 1 {
		t.Fatalf("%d rebalances, the member should have left and come back", n)
	}
	clk.Advance(time.Hour)
	if got := len(rebalancesOf(s, "stock-reservations")); got != n {
		t.Errorf("%d rebalances after the loop stopped, want %d", got, n)
	}
	// A loop starts from now.
	if err := c.SetRebalanceLoop("billing", time.Minute); err != nil {
		t.Fatal(err)
	}
	before := len(rebalancesOf(s, "billing"))
	clk.Advance(3*time.Minute + 40*time.Second) // three turns, the member back after 30 s at most
	if got := len(rebalancesOf(s, "billing")); got != before+6 {
		t.Errorf("billing: %d rebalances, want %d", got, before+6)
	}
	for _, bad := range []error{c.SetRebalanceTook("nobody", time.Second), c.SetRebalanceTook("billing", -1), c.SetRebalanceLoop("nobody", time.Second), c.SetRebalanceLoop("billing", -1)} {
		if bad == nil {
			t.Error("accepted")
		}
	}
}

// A group of the consumer protocol shows the epoch of each member and its target. At rest they are the
// epoch of the group and the assignment; while a rebalance lasts, a member is behind, with a target that
// is not its assignment; after it, all agree again. A classic group shows none, a share group the epoch.
func TestTheMembersOfAConsumerGroupCatchUpWithTheEpochAfterARebalance(t *testing.T) {
	c, clk, _ := stormCluster(t)
	agree := func(g source.Group) {
		t.Helper()
		for _, m := range g.Members {
			if m.MemberEpoch == nil || *m.MemberEpoch != g.Epoch || m.Target == nil || !reflect.DeepEqual(*m.Target, m.Assigned) {
				t.Fatalf("member %s at epoch %v, target %v: the group is at %d, assigned %v", m.ID, m.MemberEpoch, m.Target, g.Epoch, m.Assigned)
			}
		}
	}
	agree(groupOf(read(t, c), "fraud-scorer-v2"))
	clk.Advance(61 * time.Second) // the member left at 60 s, the rebalance lasts 3 s
	g := groupOf(read(t, c), "fraud-scorer-v2")
	late := 0
	for _, m := range g.Members {
		if *m.MemberEpoch < g.Epoch && !reflect.DeepEqual(*m.Target, m.Assigned) {
			late++
		}
	}
	if late == 0 {
		t.Errorf("during a rebalance, nobody is behind: %+v", g.Members)
	}
	clk.Advance(10 * time.Second) // the member is back at 63 s, and the rebalance is over by 66 s
	agree(groupOf(read(t, c), "fraud-scorer-v2"))
	for _, m := range groupOf(read(t, c), "stock-reservations").Members {
		if m.MemberEpoch != nil || m.Target != nil {
			t.Errorf("a classic member has an epoch or a target: %+v", m)
		}
	}
}

// A classic group commits nothing while it rebalances, then catches up; a past date reads the same later.
func TestAClassicGroupDoesNotCommitWhileItRebalances(t *testing.T) {
	c, clk, _ := stormCluster(t)
	const group, topic = "stock-reservations", "stock.reservations"
	committed := func() int64 {
		t.Helper()
		s, err := c.Offsets(t.Context(), []string{topic}, []string{group})
		if err != nil {
			t.Fatal(err)
		}
		return s.Commits[group][topic][0]
	}
	// The member leaves at 2 min and is back 48 s later, each rebalance 48 s long: still from 1m12 to 2m48.
	clk.Advance(80 * time.Second)
	held := committed()
	for _, d := range []time.Duration{20 * time.Second, 30 * time.Second, 30 * time.Second} { // 1m40, 2m10, 2m40
		clk.Advance(d)
		if got := committed(); got != held {
			t.Errorf("committed %d while rebalancing, was %d", got, held)
		}
	}
	clk.Advance(20 * time.Second) // 3m00, before the next rebalance
	s, err := c.Offsets(t.Context(), []string{topic}, []string{group})
	if err != nil {
		t.Fatal(err)
	}
	if got, end := s.Commits[group][topic][0], s.End[topic][0]; got <= held || end-got > 20 {
		t.Errorf("after the rebalance: committed %d (held %d), end %d", got, held, end)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	g := c.byGroup[group]
	p := &c.byName[topic].parts[0]
	if got := g.commitAt(topic, p, g.anchors[topic][0], c.groupRate(g), agentStart.Add(100*time.Second)); got != held {
		t.Errorf("1m40 read later: %d, want %d", got, held)
	}
}
