package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/collector"
	"koncierge/internal/source"
)

// The reading before a broker went silent says no speed: no end is told of its copies.
func TestLateBrokersTellNoEndToABrokerNotSteady(t *testing.T) {
	r := newRig(t)
	r.run(8)
	if err := r.sim.BrokerDown(2); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	s := r.c.coll.Latest()
	if slices.Contains(s.SizesSteady, 2) {
		t.Fatalf("broker 2 is steady: %v", s.SizesSteady)
	}
	// a copy of broker 2 that gained on its leader, 1, since the reading before
	const leader = int32(1)
	before := s.SizesBefore
	i := slices.IndexFunc(before, func(x source.ReplicaSize) bool { return x.Broker == 2 })
	if i < 0 {
		t.Fatal("no size of broker 2 before")
	}
	p := before[i]
	before[i].Size = 0
	j := slices.IndexFunc(before, func(x source.ReplicaSize) bool {
		return x.Topic == p.Topic && x.Partition == p.Partition && x.Broker != 2
	})
	before[j].Broker, before[j].Size = leader, 1000
	topo := &source.Topology{At: s.Topology.At, LogDirsAt: s.SizesBeforeAt + 60_000,
		ReplicaSizes: []source.ReplicaSize{{Topic: p.Topic, Partition: p.Partition, Broker: leader, Size: 1000}, {Topic: p.Topic, Partition: p.Partition, Broker: 2, Size: 500}},
		Topics:       []source.Topic{{Name: p.Topic, Partitions: []source.Partition{{ID: p.Partition, Leader: leader, Replicas: []int32{leader, 2}, ISR: []int32{leader}}}}}}
	out, err := r.c.lateBrokers(r.ctx, topo, map[int32][]string{2: {source.PartitionKey(p.Topic, p.Partition)}})
	if err != nil || len(out) != 1 {
		t.Fatalf("late: %+v %v", out, err)
	}
	if out[0].EndMs != 0 {
		t.Errorf("an end on one steady reading: %d", out[0].EndMs)
	}
}

// A broker whose sizes were read once only says no speed of the copies it receives.
func TestMovesTellNoSpeedToABrokerNotSteady(t *testing.T) {
	r := newRig(t)
	topo := &source.Topology{At: 120_000, LogDirsAt: 120_000,
		ReplicaSizes: []source.ReplicaSize{{Topic: "a", Broker: 1, Size: 1000}, {Topic: "a", Broker: 2, Size: 500}},
		Topics:       []source.Topic{{Name: "a", Partitions: []source.Partition{{Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1}, Adding: []int32{2}}}}}}
	v := &view{Live: true, At: topo.At, Topology: topo, Snapshot: collector.Snapshot{Topology: topo,
		SizesBefore: []source.ReplicaSize{{Topic: "a", Broker: 2}}, SizesBeforeAt: 60_000, SizesSteady: []int32{1}}}
	out, err := r.c.movesOf(r.ctx, v, 2)
	if err != nil || out == nil {
		t.Fatalf("moves: %+v %v", out, err)
	}
	if out.Rate != nil {
		t.Errorf("a speed on one reading: %v", *out.Rate)
	}
}
