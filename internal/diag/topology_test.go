package diag

import (
	"testing"

	"koncierge/internal/source"
)

func TestNetOf(t *testing.T) {
	for _, c := range []struct {
		host string
		by   int
		want string
		ok   bool
	}{
		{"10.20.3.14", NetBy24, "10.20.3.0/24", true},
		{"/10.20.3.14", NetBy24, "10.20.3.0/24", true},
		{"10.20.3.14", NetBy16, "10.20.0.0/16", true},
		{"10.20.3.14", NetNone, "", true},
		{"fd00:10:5::17", NetBy24, "fd00:10:5::/64", true},
		{"fd00:10:5::17", NetBy16, "fd00:10:5::/48", true},
		{"[fd00:10:5::17]", NetBy24, "fd00:10:5::/64", true},
		{"::ffff:10.1.2.3", NetBy24, "10.1.2.0/24", true},
		{"fe80::1%eth0", NetBy24, "fe80::/64", true},
		{"pod-7.cluster.local", NetBy24, "", false},
		{"", NetBy24, "", false},
	} {
		if got, ok := NetOf(c.host, c.by); got != c.want || ok != c.ok {
			t.Errorf("NetOf(%q, %d) = %q, %v; want %q, %v", c.host, c.by, got, ok, c.want, c.ok)
		}
	}
}

func TestClientRoot(t *testing.T) {
	for in, want := range map[string]string{
		"fraud-scoring-7f3c9e1a-1b2c-4d3e-8f90-0123456789ab-StreamThread-1-consumer":          "fraud-scoring",
		"fraud-scoring-7f3c9e1a-1b2c-4d3e-8f90-0123456789ab-StreamThread-12-restore-consumer": "fraud-scoring",
		"orders-enricher-3":          "orders-enricher",
		"orders-enricher_3":          "orders-enricher",
		"orders-enricher.3":          "orders-enricher",
		"consumer-orders-enricher-7": "consumer-orders-enricher",
		"rdkafka":                    "rdkafka",
		"":                           NoClientID,
		"7":                          "7",
		"app-7f3c9e1a-1b2c-4d3e-8f90-0123456789ab": "app",
		"7f3c9e1a-1b2c-4d3e-8f90-0123456789ab":     "7f3c9e1a-1b2c-4d3e-8f90-0123456789ab",
		"web-2-eu":                                 "web-2-eu",
	} {
		if got := ClientRoot(in); got != want {
			t.Errorf("ClientRoot(%q) = %q, want %q", in, got, want)
		}
	}
}

// topo: brokers 1..3, 1 coordinates a, 2 coordinates b, 9 (no broker) coordinates c. __consumer_offsets has 4 partitions led 1,1,2,3.
func topoFixture() (TopoInput, *source.Group, *source.Group, *source.Group) {
	t := &source.Topology{
		Brokers: []source.Broker{{ID: 1, Rack: "r1", Host: "k1"}, {ID: 2, Rack: "r2", Host: "k2"}, {ID: 3, Rack: "r3", Host: "k3"}},
		Topics: []source.Topic{
			{Name: "__consumer_offsets", Partitions: []source.Partition{{ID: 0, Leader: 1}, {ID: 1, Leader: 1}, {ID: 2, Leader: 2}, {ID: 3, Leader: 3}}},
			{Name: "t", Partitions: []source.Partition{{ID: 0, Leader: 2}, {ID: 1, Leader: 3}}},
		},
	}
	a := &source.Group{Name: "a", State: "Stable", ProtocolType: "consumer", Coordinator: 1, Members: []source.Member{
		{ID: "a1", ClientID: "app-1", ClientHost: "10.0.1.5", Assigned: map[string][]int32{"t": {0}}},
		{ID: "a2", ClientID: "app-2", ClientHost: "10.0.1.6", Assigned: map[string][]int32{"t": {1}}},
		{ID: "a3", ClientID: "app-3", ClientHost: "/10.0.1.6"}}}
	b := &source.Group{Name: "b", State: "PreparingRebalance", ProtocolType: "consumer", Coordinator: 2, Members: []source.Member{
		{ID: "b1", ClientID: "", ClientHost: "10.1.0.9", Assigned: map[string][]int32{"t": {0, 1}}}, {ID: "b2", ClientID: "x", ClientHost: "worker-3"}}}
	c := &source.Group{Name: "c", State: "Empty", ProtocolType: "consumer", Coordinator: 9}
	t.Groups = []source.Group{*a, *b, *c}
	in := TopoInput{Topology: t, Groups: []*source.Group{a, b, c},
		Lag:   func(g, _ string, p int32) (int64, bool) { return int64(10 * (p + 1)), g != "x" },
		Rate:  func(_ string, p int32) (float64, bool) { return 5, true },
		Class: func(g string) string { return map[string]string{"a": "lagging"}[g] },
		DelayMs: func(g string) (int64, bool) {
			return map[string]int64{"a": 4000, "b": 9000}[g], g != "c"
		},
		Leader:  func(g string) string { return map[string]string{"a": "a2", "b": "b1"}[g] },
		Offsets: &source.OffsetsSample{Commits: map[string]map[string]map[int32]int64{"a": {"t": {0: 1, 1: 1}}, "b": {"t": {0: 1}}}},
	}
	return in, a, b, c
}

func TestMachineTopology(t *testing.T) {
	in, _, _, _ := topoFixture()
	m := MachineTopologyOf(in, NetBy24)
	if m.HostsTotal != 4 || m.NoMemberGroups != 1 || m.Undescribed != 0 || m.SharedHosts != 0 {
		t.Fatalf("%+v", m)
	}
	by := map[string]HostRow{}
	for _, h := range m.Hosts {
		by[h.Host] = h
	}
	h := by["10.0.1.6"] // two members of one group: one holds a partition, the other none; a2 is the leader
	if h.Members != 2 || h.Groups != 1 || h.Topics != 1 || h.IdleMembers != 1 || h.Leaders != 1 || h.Lag != 20 || !h.LagKnown || h.ReadRate != 5 ||
		h.DelayHiMs != 4000 || h.States["Stable"] != 1 || h.Classes["lagging"] != 1 || h.Net != "10.0.1.0/24" {
		t.Errorf("10.0.1.6: %+v", h)
	}
	if h := by["10.1.0.9"]; h.ClientRoots[0].Root != NoClientID || h.Lag != 30 || h.Leaders != 1 || h.Net != "10.1.0.0/24" {
		t.Errorf("10.1.0.9: %+v", h)
	}
	if h := by["worker-3"]; h.Net != "" || h.IdleMembers != 1 || h.ClientRoots[0].Root != "x" {
		t.Errorf("worker-3: %+v", h)
	}
	var withNet, other int
	for _, n := range m.Nets {
		if n.Net == "" {
			other = n.Hosts
		} else {
			withNet += n.Hosts
		}
	}
	if withNet != 3 || other != 1 || m.Nets[len(m.Nets)-1].Net != "" {
		t.Errorf("nets: %+v", m.Nets)
	}
	// no grouping: every IP address in one net named ""
	if m := MachineTopologyOf(in, NetNone); len(m.Nets) != 1 || m.Nets[0].Hosts != 4 {
		t.Errorf("none: %+v", m.Nets)
	}
	// a group whose description failed counts apart
	in.Groups[2].Undescribed, in.Groups[2].Members = true, nil
	if m := MachineTopologyOf(in, NetBy24); m.Undescribed != 1 || m.NoMemberGroups != 0 {
		t.Errorf("undescribed: %+v", m)
	}
}

func TestASharedAddress(t *testing.T) {
	g := &source.Group{Name: "big", State: "Stable", ProtocolType: "consumer"}
	for i := 0; i < SharedHostMembers; i++ {
		g.Members = append(g.Members, source.Member{ID: string(rune('a' + i)), ClientHost: "10.9.9.9"})
	}
	m := MachineTopologyOf(TopoInput{Groups: []*source.Group{g}}, NetBy24)
	if m.SharedHosts != 1 || m.Hosts[0].Members != SharedHostMembers || m.Hosts[0].IdleMembers != SharedHostMembers {
		t.Errorf("%+v", m)
	}
}

func TestBrokerTopology(t *testing.T) {
	in, _, _, _ := topoFixture()
	in.Stale = map[int32]source.Stale{3: {Since: 1}}
	bt := BrokerTopologyOf(in)
	if len(bt.Brokers) != 3 || bt.OffsetsPartitionsTotal != 4 || bt.NoCoordinator != 1 {
		t.Fatalf("%+v", bt)
	}
	b1, b2, b3 := bt.Brokers[0], bt.Brokers[1], bt.Brokers[2]
	if b1.Coordinated != 1 || b1.OffsetsPartitions != 2 || b1.CoordinatedClasses["lagging"] != 1 || b1.CoordinatedStates["Stable"] != 1 || b1.Unreachable {
		t.Errorf("b1: %+v", b1)
	}
	if b2.Coordinated != 1 || b2.CoordinatedGroups[0] != "b" || b2.OffsetsPartitions != 1 {
		t.Errorf("b2: %+v", b2)
	}
	// b2 leads t/0, read by a and b; b3 leads t/1, read by a: a's lag there is 20
	if b2.Exposed.Groups != 2 || b2.Exposed.Lag != 20 || !b2.Exposed.LagKnown || b2.Exposed.Classes["lagging"] != 1 {
		t.Errorf("b2 exposed: %+v", b2.Exposed)
	}
	if !b3.Unreachable || b3.Exposed.Groups != 1 || b3.Exposed.Lag != 20 {
		t.Errorf("b3: %+v", b3)
	}
	// a filter that keeps nothing of group a leaves b3 with nothing exposed
	in.Groups = in.Groups[1:]
	if b3 := BrokerTopologyOf(in).Brokers[2]; b3.Exposed.Groups != 0 {
		t.Errorf("filtered: %+v", b3.Exposed)
	}
}

// At a past date there is no position: the groups that read through a broker are the ones whose members were assigned a partition it
// leads, the lag unknown (never 0).
func TestBrokerTopologyAtAPastDateCountsTheAssignedPartitions(t *testing.T) {
	in, _, _, _ := topoFixture()
	in.Offsets = nil
	bt := BrokerTopologyOf(in)
	// b2 leads t/0 (a1, b1), b3 leads t/1 (a2, b1)
	for _, b := range bt.Brokers[1:] {
		if b.Exposed.Groups != 2 || b.Exposed.LagKnown {
			t.Errorf("broker %d: %+v", b.ID, b.Exposed)
		}
	}
	if b1 := bt.Brokers[0]; b1.Exposed.Groups != 0 {
		t.Errorf("b1: %+v", b1.Exposed)
	}
}

func TestCoordinatorUnreachable(t *testing.T) {
	in, _, _, _ := topoFixture()
	if CoordinatorUnreachable(in.Topology, nil, 1) {
		t.Error("broker 1 answers")
	}
	if !CoordinatorUnreachable(in.Topology, nil, 9) {
		t.Error("9 is no broker")
	}
	if !CoordinatorUnreachable(in.Topology, map[int32]source.Stale{2: {}}, 2) {
		t.Error("2 is set aside")
	}
	if CoordinatorUnreachable(in.Topology, nil, 0) == false {
		t.Error("0 is a valid identifier, here not a broker")
	}
	if !CoordinatorUnreachable(nil, nil, 1) {
		t.Error("no reading")
	}
}
