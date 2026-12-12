package diag

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/sim"
	"koncierge/internal/source"
)

var t0 = time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)

// known is what the history remembers of the brokers.
func known(t *source.Topology) map[int32]source.Broker {
	out := map[int32]source.Broker{}
	for _, b := range t.Brokers {
		out[b.ID] = b
	}
	return out
}

func small(t *testing.T) (*sim.Cluster, *clock.Manual, map[int32]source.Broker) {
	t.Helper()
	clk := clock.NewManual(t0)
	c, err := sim.New("small", clk)
	if err != nil {
		t.Fatal(err)
	}
	topo := read(t, c)
	return c, clk, known(topo)
}

func read(t *testing.T, c *sim.Cluster) *source.Topology {
	t.Helper()
	topo, err := c.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return topo
}

func byKind(issues []Issue, kind string) *Issue {
	for i := range issues {
		if issues[i].Kind == kind {
			return &issues[i]
		}
	}
	return nil
}

func itemNames(iss *Issue) map[string]bool {
	out := map[string]bool{}
	if iss != nil {
		for _, it := range iss.Items {
			out[it.Name] = true
		}
	}
	return out
}

func TestIssuesKnowTheirBrokers(t *testing.T) {
	c, _, kn := small(t)
	issues := Issues(Input{Topology: read(t, c), Known: kn})
	iss := byKind(issues, KindExposedMachine)
	if iss == nil || len(iss.Focus.Brokers) != 3 || iss.Focus.Brokers[0] != 1 || iss.Focus.Brokers[2] != 3 {
		t.Errorf("hot-events is on brokers 1, 2 and 3: %+v", iss)
	}
}

func TestMapOfTheBench(t *testing.T) {
	c, _, kn := small(t)
	m := BuildMap(Input{Topology: read(t, c), Known: kn})
	if len(m.Racks) != 3 {
		t.Fatalf("racks: %+v", m.Racks)
	}
	replicas, leaders := 0, 0
	for i, rack := range m.Racks {
		letter := string(rune('a' + i))
		if rack.Name != "dc-"+letter || len(rack.Machines) != 1 || rack.Machines[0].Name != "kafka-"+letter || len(rack.Machines[0].Brokers) != 4 {
			t.Errorf("rack %d: %+v", i, rack)
		}
		for _, b := range rack.Machines[0].Brokers {
			replicas += b.Replicas
			leaders += b.Leaders
			if b.Lost || b.DiskTotal <= 0 || b.Bytes == 0 {
				t.Errorf("broker: %+v", b)
			}
		}
	}
	if replicas != m.Counts.Replicas || leaders != m.Counts.Partitions {
		t.Errorf("%d replicas, %d leaders for %+v", replicas, leaders, m.Counts)
	}
	if b := m.Racks[0].Machines[0].Brokers[0]; !b.Voter || !b.Quorum {
		t.Errorf("broker 1 is the quorum leader: %+v", b)
	}
}

func TestIssuesOfAHealthyBench(t *testing.T) {
	c, _, kn := small(t)
	lags := []GroupLag{
		{Group: "analytics", Topic: "orders", Lag: 1998},
		{Group: "billing", Topic: "orders"},
		{Group: "payments-svc", Topic: "payments"},
		{Group: "clickstream-agg", Topic: "clickstream", Lag: 6000, Growing: true, Since: 1000},
	}
	issues := Issues(Input{Topology: read(t, c), Known: kn, Lags: lags})
	if iss := byKind(issues, KindExposedBroker); !itemNames(iss)["legacy-events"] || iss.Total != 1 {
		t.Errorf("exposed to one broker: %+v", iss)
	}
	if iss := byKind(issues, KindExposedMachine); !itemNames(iss)["hot-events"] || iss.Total != 1 {
		t.Errorf("exposed to one machine: %+v", iss)
	}
	if iss := byKind(issues, KindStoppedWithLag); !itemNames(iss)["analytics"] || iss.Counts.Lag != 1998 {
		t.Errorf("stopped: %+v", iss)
	}
	if iss := byKind(issues, KindGrowingLag); !itemNames(iss)["clickstream-agg"] || iss.Since != 1000 {
		t.Errorf("growing: %+v", iss)
	}
	if iss := byKind(issues, KindNoReader); !itemNames(iss)["audit-log"] {
		t.Errorf("no reader: %+v", iss)
	}
	for _, kind := range []string{KindMachineLost, KindBrokerLost, KindOffline, KindUnderMinISR, KindOutOfISR, KindReassignment, KindDiskFull, KindDiskImbalance} {
		if iss := byKind(issues, kind); iss != nil {
			t.Errorf("unexpected issue: %+v", iss)
		}
	}
}

// One lost machine is one line, whatever the number of partitions.
func TestMachineLossIsOneCause(t *testing.T) {
	c, _, kn := small(t)
	if err := c.MachineDown("kafka-b"); err != nil {
		t.Fatal(err)
	}
	topo := read(t, c)
	issues := Issues(Input{Topology: topo, Known: kn})
	iss := byKind(issues, KindMachineLost)
	if iss == nil || iss.Subject != "kafka-b" || iss.Severity != Severe || iss.Counts.Brokers != 4 || iss.Focus.Machine != "kafka-b" {
		t.Fatalf("machine lost: %+v", iss)
	}
	if issues[0].ID != iss.ID {
		t.Errorf("the cause is not first: %+v", issues[0])
	}
	if iss.Counts.UnderReplicated == 0 || iss.Counts.Partitions == 0 {
		t.Errorf("counts: %+v", iss.Counts)
	}
	for _, kind := range []string{KindBrokerLost, KindOutOfISR, KindUnderMinISR, KindOffline} {
		if other := byKind(issues, kind); other != nil {
			t.Errorf("not charged to the cause: %+v", other)
		}
	}
	m := BuildMap(Input{Topology: topo, Known: kn})
	mb := m.Racks[1].Machines[0]
	if !mb.Lost || len(mb.Brokers) != 4 || !mb.Brokers[0].Lost || mb.Brokers[0].Host != "kafka-b" {
		t.Errorf("lost machine on the map: %+v", mb)
	}
	if !m.Racks[1].Lost {
		t.Errorf("the rack holds only that machine: %+v", m.Racks[1])
	}
}

func TestAReplicaOnItsWayIsNotLate(t *testing.T) {
	topo := &source.Topology{
		Brokers: []source.Broker{{ID: 1}, {ID: 2}, {ID: 3}},
		Topics: []source.Topic{{Name: "t", Partitions: []source.Partition{
			{ID: 0, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1}},
			{ID: 1, Leader: 1, Replicas: []int32{1, 3}, ISR: []int32{1}, Adding: []int32{3}},
		}}},
	}
	in := Input{Topology: topo, Known: known(topo)}
	counts := map[int32]MapBroker{}
	for _, rack := range BuildMap(in).Racks {
		for _, m := range rack.Machines {
			for _, b := range m.Brokers {
				counts[b.ID] = b
			}
		}
	}
	if b := counts[2]; b.OutOfISR != 1 || b.Adding != 0 {
		t.Errorf("a late replica: %+v", b)
	}
	if b := counts[3]; b.OutOfISR != 0 || b.Adding != 1 || b.Replicas != 1 {
		t.Errorf("a replica on its way: %+v", b)
	}
	b, _ := BrokerDetail(in, 3)
	if len(b.Items) != 1 || b.Items[0].Role != RoleAdding || !b.Items[0].Moving {
		t.Errorf("the zoom: %+v", b.Items)
	}
}

func TestRackAndBrokerCauses(t *testing.T) {
	spec, err := sim.Preset("small")
	if err != nil {
		t.Fatal(err)
	}
	spec.MachinesPerRack = 2
	spec.BrokersPerMachine = 2
	spec.Topics = []sim.TopicSpec{{Name: "t", Partitions: 8, RF: 3}}
	spec.Groups = nil
	spec.Script = nil
	clk := clock.NewManual(t0)
	c := sim.NewSpec(spec, clk)
	kn := known(read(t, c))

	if err := c.BrokerDown(1); err != nil {
		t.Fatal(err)
	}
	issues := Issues(Input{Topology: read(t, c), Known: kn})
	if iss := byKind(issues, KindBrokerLost); iss == nil || iss.Subject != "1" || iss.Severity != Severe {
		t.Errorf("broker lost: %+v", issues)
	}
	if err := c.RackDown("dc-a"); err != nil {
		t.Fatal(err)
	}
	issues = Issues(Input{Topology: read(t, c), Known: kn})
	iss := byKind(issues, KindRackLost)
	if iss == nil || iss.Subject != "dc-a" || iss.Counts.Brokers != 4 || iss.Focus.Rack != "dc-a" {
		t.Fatalf("rack lost: %+v", issues)
	}
	if byKind(issues, KindMachineLost) != nil || byKind(issues, KindBrokerLost) != nil {
		t.Errorf("the widest domain wins: %+v", issues)
	}
}

// A broker the history never saw is lost all the same.
func TestLostBrokerUnknownToTheHistory(t *testing.T) {
	c, _, _ := small(t)
	if err := c.BrokerDown(9); err != nil {
		t.Fatal(err)
	}
	issues := Issues(Input{Topology: read(t, c)})
	if iss := byKind(issues, KindBrokerLost); iss == nil || iss.Subject != "9" {
		t.Errorf("issues: %+v", issues)
	}
}

// A broker removed with nothing on it is not an incident.
func TestRemovedBrokerIsNotLost(t *testing.T) {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1, Rack: "a"}, {ID: 2, Rack: "b"}}}
	topo.Topics = []source.Topic{{Name: "t", MinISR: 1, Partitions: []source.Partition{{ID: 0, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1, 2}}}}}
	kn := map[int32]source.Broker{1: {ID: 1}, 2: {ID: 2}, 3: {ID: 3, Rack: "c"}}
	if issues := Issues(Input{Topology: topo, Known: kn}); byKind(issues, KindBrokerLost) != nil {
		t.Errorf("issues: %+v", issues)
	}
	if m := BuildMap(Input{Topology: topo, Known: kn}); len(m.Racks) != 2 {
		t.Errorf("map: %+v", m.Racks)
	}
}

func TestPartitionProblemsWithoutACause(t *testing.T) {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1, Rack: "a"}, {ID: 2, Rack: "b"}, {ID: 3, Rack: "c"}}}
	topo.Topics = []source.Topic{{Name: "t", MinISR: 2, Partitions: []source.Partition{
		{ID: 0, Leader: -1, Replicas: []int32{1, 2, 3}},
		{ID: 1, Leader: 1, Replicas: []int32{1, 2, 3}, ISR: []int32{1}},
		{ID: 2, Leader: 1, Replicas: []int32{1, 2, 3}, ISR: []int32{1, 2}},
		{ID: 3, Leader: 1, Replicas: []int32{1, 2, 3, 4}, ISR: []int32{1, 2, 3}, Adding: []int32{4}, Removing: []int32{3}},
	}}}
	topo.Sort()
	topo.Brokers = append(topo.Brokers, source.Broker{ID: 4, Rack: "a"})
	issues := Issues(Input{Topology: topo})
	if iss := byKind(issues, KindOffline); iss == nil || iss.Counts.Offline != 1 || iss.Severity != Severe {
		t.Errorf("offline: %+v", iss)
	}
	if iss := byKind(issues, KindUnderMinISR); iss == nil || iss.Counts.UnderMinISR != 1 {
		t.Errorf("under min ISR: %+v", iss)
	}
	var three *Issue
	for i := range issues {
		if issues[i].ID == KindOutOfISR+":3" {
			three = &issues[i]
		}
	}
	if three == nil || three.Counts.UnderReplicated != 2 || three.Subject != "3" {
		t.Errorf("out of ISR on broker 3: %+v", issues)
	}
	if iss := byKind(issues, KindReassignment); iss == nil || iss.Counts.Partitions != 1 || iss.Severity != Info {
		t.Errorf("reassignment: %+v", iss)
	}
}

func TestDisks(t *testing.T) {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1}, {ID: 2}, {ID: 3}}}
	topo.LogDirs = []source.LogDir{{Broker: 1, Dir: "/d", Total: 100, Usable: 4}, {Broker: 2, Dir: "/d", Total: 100, Usable: 80}, {Broker: 3, Dir: "/d", Total: 100, Usable: 70}}
	issues := Issues(Input{Topology: topo})
	if iss := byKind(issues, KindDiskFull); iss == nil || iss.Severity != Severe || iss.Items[0].Name != "1" || iss.Items[0].Value != 96 {
		t.Errorf("disk full: %+v", iss)
	}
	if iss := byKind(issues, KindDiskImbalance); iss == nil || iss.Items[0].Name != "1" || iss.Items[1].Name != "2" {
		t.Errorf("imbalance: %+v", iss)
	}
	topo.LogDirs[0].Usable = 75
	if issues := Issues(Input{Topology: topo}); byKind(issues, KindDiskImbalance) != nil || byKind(issues, KindDiskFull) != nil {
		t.Errorf("even disks: %+v", issues)
	}
}

func TestExposure(t *testing.T) {
	c, _, kn := small(t)
	topo := read(t, c)
	in := Input{Topology: topo, Known: kn}
	check := func(scope, name string) Exposure {
		t.Helper()
		e, ok := Expose(in, scope, name)
		if !ok {
			t.Fatalf("%s %s not found", scope, name)
		}
		return e
	}
	// RF 3 on three racks at min ISR 2: a rack loss hurts only
	// the two exposed topics.
	rack := check(ScopeRack, "dc-a")
	if len(rack.Brokers) != 4 || rack.Offline != 5 || rack.UnderMinISR != 0 || rack.TopicsTotal == 0 {
		t.Errorf("dc-a: %+v", rack)
	}
	if rack.Topics[0].Name != "hot-events" || rack.Topics[0].Offline != 3 {
		t.Errorf("worst topic: %+v", rack.Topics[0])
	}
	m := check(ScopeMachine, "kafka-b")
	if m.Offline != 0 || m.UnderMinISR != 0 || m.UnderReplicated == 0 {
		t.Errorf("kafka-b: %+v", m)
	}
	b := check(ScopeBroker, "1")
	if len(b.Brokers) != 1 || b.Offline != 2 {
		t.Errorf("broker 1: %+v", b)
	}
	if _, ok := Expose(in, ScopeMachine, "nope"); ok {
		t.Error("unknown machine found")
	}
	// The simulation agrees with the real thing.
	if err := c.RackDown("dc-a"); err != nil {
		t.Fatal(err)
	}
	after := read(t, c).Counts()
	if after.Offline != rack.Offline {
		t.Errorf("simulated %d offline, real %d", rack.Offline, after.Offline)
	}
}

func TestGrowing(t *testing.T) {
	for _, tc := range []struct {
		lags []int64
		want bool
	}{
		{[]int64{10, 20, 30, 40}, true},
		{[]int64{6000, 6100, 6150, 6300, 6450, 6500}, true},
		{[]int64{5, 40, 3, 50, 2, 45}, false},
		{[]int64{100, 100, 100, 100}, false},
		{[]int64{40, 30, 20, 10}, false},
		{[]int64{1, 2, 3}, false},
		{nil, false},
	} {
		if got := Growing(tc.lags); got != tc.want {
			t.Errorf("Growing(%v) = %v", tc.lags, got)
		}
	}
}

func BenchmarkIssuesLarge(b *testing.B) {
	c, err := sim.New("large", clock.NewManual(t0))
	if err != nil {
		b.Fatal(err)
	}
	topo, err := c.Topology(context.Background())
	if err != nil {
		b.Fatal(err)
	}
	in := Input{Topology: topo, Known: known(topo)}
	b.ResetTimer()
	for b.Loop() {
		Issues(in)
		BuildMap(in)
	}
}
