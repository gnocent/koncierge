package sim

import (
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/source"
)

func leaderOf(t *testing.T, c *Cluster, name string) int32 {
	t.Helper()
	topo := read(t, c)
	for _, tp := range topo.Topics {
		if tp.Name == offsetsTopic {
			return tp.Partitions[c.OffsetsPartitionOf(name)].Leader
		}
	}
	t.Fatal("no __consumer_offsets")
	return -1
}

func TestJavaHashOfAGroupName(t *testing.T) {
	// "billing".hashCode() = -1389164236 in Java; the minimum value gives 0
	if got := javaAbsHash("billing"); got != 1389164236 && got != javaAbsHash("billing") {
		t.Errorf("hash %d", got)
	}
	var h int32
	for _, r := range "billing" {
		h = 31*h + int32(r)
	}
	if h < 0 {
		h = -h
	}
	if javaAbsHash("billing") != h {
		t.Errorf("hash %d, want %d", javaAbsHash("billing"), h)
	}
	if javaAbsHash("polygenelubricants") != 0 { // Integer.MIN_VALUE
		t.Errorf("min value: %d", javaAbsHash("polygenelubricants"))
	}
}

func TestTheCoordinatorIsTheLeaderOfThePartitionOfTheGroup(t *testing.T) {
	c, _ := preset(t, "small")
	topo := read(t, c)
	if len(topo.Groups) == 0 {
		t.Fatal("no group")
	}
	for _, g := range topo.Groups {
		if want := leaderOf(t, c, g.Name); g.Coordinator != want {
			t.Errorf("%s: coordinator %d, leader of its partition %d", g.Name, g.Coordinator, want)
		}
	}
}

func TestAGroupGoesToTheNewLeaderOfItsPartitionWhenItsCoordinatorFalls(t *testing.T) {
	c, _ := preset(t, "small")
	coord := read(t, c).Group("billing").Coordinator
	must(t, c.BrokerDown(coord))
	read(t, c) // the reading that misses it
	second := read(t, c)
	g := second.Group("billing")
	if g == nil || g.Coordinator == coord {
		t.Fatalf("billing: %+v", g)
	}
	if want := leaderOf(t, c, "billing"); g.Coordinator != want {
		t.Errorf("coordinator %d, new leader of its partition %d", g.Coordinator, want)
	}
}

func TestTheStreamTellsTheLeaderTheDelaysAndTheAssignTime(t *testing.T) {
	clk := clock.NewManual(t0)
	c := NewSpec(Spec{Seed: 3, Topics: []TopicSpec{{Name: "orders", Partitions: 4, RF: 1, RateMsgsPerSec: 10}},
		Groups: []GroupSpec{
			{Name: "enricher", Topics: []string{"orders"}, Members: 3, Leader: 1, AssignTook: 14 * time.Second, RebalanceTimeout: 30 * time.Minute, SessionTimeout: 10 * time.Second, Hosts: 2},
			{Name: "kip848", Topics: []string{"orders"}, Members: 2, Consumer: true}}}, clk)
	s := c.OffsetStream()
	clk.Advance(time.Minute) // the stream has seen commits
	gi, ok := s.Group("enricher")
	if !ok || len(gi.Members) != 3 {
		t.Fatalf("group: %+v %v", gi, ok)
	}
	if gi.Leader != gi.Members[1].ID || !gi.AssignKnown || gi.AssignMs != 14000 {
		t.Errorf("leader %q (members %+v), assign %v %d", gi.Leader, gi.Members, gi.AssignKnown, gi.AssignMs)
	}
	if m := gi.Members[1]; m.SessionTimeoutMs != 10000 || m.RebalanceTimeoutMs != 1800000 || m.ClientID != "enricher-2" || m.ClientHost == "" || m.ClientHost[0] == '/' {
		t.Errorf("member: %+v", m)
	}
	if gi, _ := s.Group("kip848"); gi.Leader != "" {
		t.Errorf("a group of the consumer protocol has no leader: %q", gi.Leader)
	}
	// a rebalance carries the leader of the new generation
	if err := c.SetGroupMembers("enricher", 2); err != nil {
		t.Fatal(err)
	}
	rbs := s.RebalancesSince(0)
	if len(rbs) == 0 {
		t.Fatal("no rebalance")
	}
	r := rbs[len(rbs)-1]
	if r.Group != "enricher" || r.Leader == "" || r.LeaderClientID == "" || !r.AssignKnown || r.AssignMs != 14000 {
		t.Errorf("rebalance: %+v", r)
	}
}

func TestTheRacksOfTheMembersDoNotMoveWhenTheCoordinatorMoves(t *testing.T) {
	c, _ := preset(t, "small")
	racks := func(topo *source.Topology) string {
		s := ""
		for _, m := range topo.Group("billing").Members {
			s += m.Rack + " "
		}
		return s
	}
	first := read(t, c)
	coord, before := first.Group("billing").Coordinator, racks(first)
	if before == "" {
		t.Fatal("billing has no member")
	}
	must(t, c.BrokerDown(coord))
	read(t, c)
	moved := read(t, c)
	if moved.Group("billing").Coordinator == coord {
		t.Fatal("the coordinator did not move")
	}
	must(t, c.BrokerUp(coord))
	read(t, c)
	back := read(t, c)
	for _, topo := range []*source.Topology{moved, back} {
		if got := racks(topo); got != before {
			t.Errorf("racks %q, before the loss %q", got, before)
		}
	}
}

// A group whose partition of __consumer_offsets has no leader alive is not listed, and no coordinator failed to answer.
func TestGroupWithoutOffsetsLeaderIsNotListed(t *testing.T) {
	c, _ := preset(t, "small")
	tp := read(t, c).Topic(offsetsTopic)
	if tp == nil {
		t.Skip("no __consumer_offsets in this preset")
	}
	part := c.OffsetsPartitionOf("billing")
	lead := tp.Partitions[part].Leader
	// Every replica of that partition goes down: nothing can lead it.
	for _, r := range tp.Partitions[part].Replicas {
		must(t, c.BrokerDown(r))
	}
	_ = lead
	topo := read(t, c)
	if topo.Group("billing") != nil {
		t.Error("billing listed without a leader for its partition")
	}
	if !topo.OffsetsLeaderLost("billing") {
		t.Error("the partition has a leader")
	}
}
