package sim

import (
	"slices"
	"testing"
	"time"

	"koncierge/internal/clock"
)

func suiteCluster(t *testing.T) (*Cluster, *clock.Manual) {
	t.Helper()
	s := smallSpec()
	suiteCoordinators(&s, "orders")
	s.Groups = append(s.Groups, suiteStatic("clickstream"))
	clk := clock.NewManual(t0)
	return NewSpec(s, clk), clk
}

func TestSuiteNineGroupsLoseTheirCoordinatorWithTheBroker(t *testing.T) {
	c, clk := suiteCluster(t)
	names := SuiteLostNames()
	if len(names) != SuiteLostGroups {
		t.Fatalf("%d names", len(names))
	}
	topo := read(t, c)
	for _, n := range names {
		if g := topo.Group(n); g == nil || g.Coordinator != SuiteLostBroker || suiteHashes(n) != SuiteLostPartition {
			t.Fatalf("%s: %+v", n, g)
		}
	}
	must(t, c.BrokerDown(SuiteLostBroker))
	clk.Advance(time.Minute)
	for range 2 { // never moved to another broker, however many readings
		topo = read(t, c)
		for _, n := range names {
			if topo.Group(n) != nil {
				t.Errorf("%s is still listed", n)
			}
		}
		if topo.GroupsIncomplete || topo.Group("billing") == nil || topo.Group(SuiteStatic) == nil {
			t.Errorf("incomplete %v, billing %v", topo.GroupsIncomplete, topo.Group("billing"))
		}
		if !topo.GroupUnread(names[0]) || topo.GroupUnread("billing") {
			t.Error("GroupUnread")
		}
	}
	must(t, c.BrokerUp(SuiteLostBroker))
	topo = read(t, c)
	for _, n := range names {
		if topo.Group(n) == nil {
			t.Errorf("%s did not come back", n)
		}
	}
}

func TestSuiteStaticMemberGone(t *testing.T) {
	c, clk := suiteCluster(t)
	read(t, c)
	c.OffsetStream() // the stream begins
	clk.Advance(time.Minute)
	first := sample(t, c)
	must(t, c.LoseMember(SuiteStatic, SuiteStaticGone))
	clk.Advance(5 * time.Minute)
	topo, last := read(t, c), sample(t, c)
	g := topo.Group(SuiteStatic)
	if g == nil || len(g.Members) != 3 || g.Members[SuiteStaticGone].InstanceID != "pod-2" || g.State != "Stable" {
		t.Fatalf("group: %+v", g)
	}
	gone := g.Members[SuiteStaticGone].Assigned["clickstream"]
	if len(gone) != 4 {
		t.Fatalf("partitions of the gone member: %v", gone)
	}
	for p, was := range first.Commits[SuiteStatic]["clickstream"] {
		moved := last.Commits[SuiteStatic]["clickstream"][p] > was
		if slices.Contains(gone, p) == moved {
			t.Errorf("partition %d: gone member's %v, moved %v", p, slices.Contains(gone, p), moved)
		}
	}
	st, ok := c.OffsetStream().Group(SuiteStatic)
	if !ok {
		t.Fatal("no stream group")
	}
	if st.Members[0].SessionTimeoutMs != int32(suiteSession.Milliseconds()) {
		t.Errorf("stream: %+v", st.Members)
	}
}

func TestSuiteErasedPositionsAreAggregatedInTheStream(t *testing.T) {
	s := smallSpec()
	suiteStream(&s, "orders", "payments", "clickstream")
	clk := clock.NewManual(t0)
	c := NewSpec(s, clk)
	c.OffsetStream()
	clk.Advance(time.Hour)
	must(t, c.SetGroupBehaviour(SuiteDeleted, Stopped))
	clk.Advance(time.Hour)
	must(t, c.EraseOffsets(SuiteExpired, "orders"))
	must(t, c.EraseOffsets(SuiteDeleted, "payments"))
	fs, dropped := c.OffsetStream().ForgetsSince(0)
	if dropped != 0 || len(fs) != 2 {
		t.Fatalf("forgets: %d, dropped %d", len(fs), dropped)
	}
	exp, del := fs[0], fs[1]
	if exp.Group != SuiteExpired || exp.Partitions != 6 || exp.Held != 0 || !exp.LastCommit.IsZero() {
		t.Errorf("expired: %+v", exp)
	}
	if del.Group != SuiteDeleted || del.Partitions != 3 || del.Held != 3 || del.LastCommit.IsZero() || !del.LastCommit.Before(del.From) {
		t.Errorf("deleted: %+v", del)
	}
	if more, _ := c.OffsetStream().ForgetsSince(2); len(more) != 0 {
		t.Errorf("after the last: %+v", more)
	}
	if topo := read(t, c); topo.Group(SuiteExpired) == nil || sample(t, c).Commits[SuiteDeleted]["payments"] != nil {
		t.Error("the group stays, its positions do not")
	}
	// The assignor and the rebalances of the group that loses a member.
	clk.Advance(22 * time.Hour)
	n := 0
	for _, r := range c.OffsetStream().RebalancesSince(0) {
		if r.Group == SuiteRange && r.Protocol == "range" {
			n++
		}
	}
	if n < 6 || n > 8 {
		t.Errorf("%d rebalances of %s in 24 hours", n, SuiteRange)
	}
}

func TestSuitePresetReplayedOver24Hours(t *testing.T) {
	c, clk := preset(t, "suite")
	c.OffsetStream()
	clk.Advance(24 * time.Hour)
	topo := read(t, c)
	if topo.GroupsIncomplete || topo.Group(SuiteStatic) == nil || topo.Group(SuiteRange) == nil {
		t.Fatalf("incomplete %v, static %v", topo.GroupsIncomplete, topo.Group(SuiteStatic))
	}
	for _, n := range SuiteLostNames() {
		if topo.Group(n) != nil {
			t.Errorf("%s is listed although its coordinator is down", n)
		}
	}
	if fs, _ := c.OffsetStream().ForgetsSince(0); len(fs) != 3 { // billing-archive, ledger-replayer, nightly-export
		t.Errorf("%d erasures", len(fs))
	}
	if topo.Group(SuiteVanished) != nil || topo.Group(SuiteExpired) == nil {
		t.Error("the group that Kafka forgot is listed, or the one that only lost its positions is not")
	}
}

// A group that Kafka forgets with its positions leaves the list, and its null values say that the group went too.
func TestSuiteAnExpiredGroupLeavesTheList(t *testing.T) {
	s := smallSpec()
	suiteStream(&s, "orders", "payments", "clickstream")
	clk := clock.NewManual(t0)
	c := NewSpec(s, clk)
	c.OffsetStream()
	clk.Advance(time.Hour)
	if read(t, c).Group(SuiteVanished) == nil {
		t.Fatal("the group is there before")
	}
	must(t, c.ExpireGroup(SuiteVanished))
	if read(t, c).Group(SuiteVanished) != nil {
		t.Error("the group stays in the list")
	}
	fs, _ := c.OffsetStream().ForgetsSince(0)
	if len(fs) != 1 || fs[0].Group != SuiteVanished || !fs[0].Whole {
		t.Errorf("forgets: %+v", fs)
	}
	if c.ExpireGroup(SuiteVanished) == nil || c.ExpireGroup(SuiteDeleted) == nil {
		t.Error("a missing group or one with members is not expired")
	}
}
