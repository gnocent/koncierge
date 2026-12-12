package diag

import (
	"testing"

	"koncierge/internal/source"
)

func impactTopo(topics ...source.Topic) *source.Topology {
	t := &source.Topology{Topics: topics}
	for _, id := range []int32{1, 2, 3} {
		t.Brokers = append(t.Brokers, source.Broker{ID: id, Host: "h"})
	}
	return t
}

func TestPotentialImpactFactorOneAndMinimumTwoOfTwo(t *testing.T) {
	topo := impactTopo(
		source.Topic{Name: "one", MinISR: 1, Partitions: []source.Partition{{ID: 0, Leader: 1, Replicas: []int32{1}, ISR: []int32{1}}}},
		source.Topic{Name: "two", MinISR: 2, Partitions: []source.Partition{{ID: 0, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1, 2}}}},
		source.Topic{Name: "three", MinISR: 2, Partitions: []source.Partition{{ID: 0, Leader: 2, Replicas: []int32{2, 1, 3}, ISR: []int32{2, 1, 3}}}},
	)
	topo.Groups = []source.Group{{Name: "g", Coordinator: 1}, {Name: "h", Coordinator: 3}}
	groups := []BrokerGroup{{Group: "g", Coordinator: true}, {Group: "r", Partitions: 2, Leaders: 2, Lag: 9, LagKnown: true}}
	got, ok := PotentialImpact(Input{Topology: topo}, 1, groups)
	if !ok || got.Offline != 1 || got.UnderMinISR != 1 || got.UnderReplicated != 3 || got.LeadersMoved != 1 {
		t.Fatalf("%+v", got)
	}
	if len(got.Coordinated) != 1 || got.Coordinated[0].Group != "g" || len(got.Groups) != 1 || got.Groups[0].Group != "r" {
		t.Errorf("groups: %+v %+v", got.Coordinated, got.Groups)
	}
	if _, ok := PotentialImpact(Input{Topology: topo}, 99, nil); ok {
		t.Error("an unknown broker has no impact")
	}
}

func TestRealImpactComparesWithTheClusterBeforeTheDeparture(t *testing.T) {
	before := impactTopo(
		source.Topic{Name: "one", MinISR: 1, Partitions: []source.Partition{{ID: 0, Leader: 1, Replicas: []int32{1}, ISR: []int32{1}}}},
		source.Topic{Name: "two", MinISR: 2, Partitions: []source.Partition{{ID: 0, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1, 2}}}},
		source.Topic{Name: "three", MinISR: 2, Partitions: []source.Partition{{ID: 0, Leader: 1, Replicas: []int32{1, 2, 3}, ISR: []int32{1, 2, 3}}}},
	)
	before.Groups = []source.Group{{Name: "g", Coordinator: 1}, {Name: "h", Coordinator: 2}}
	now := impactTopo(
		source.Topic{Name: "one", MinISR: 1, Partitions: []source.Partition{{ID: 0, Leader: -1, Replicas: []int32{1}, ISR: nil}}},
		source.Topic{Name: "two", MinISR: 2, Partitions: []source.Partition{{ID: 0, Leader: 2, Replicas: []int32{1, 2}, ISR: []int32{2}}}},
		source.Topic{Name: "three", MinISR: 2, Partitions: []source.Partition{{ID: 0, Leader: 2, Replicas: []int32{1, 2, 3}, ISR: []int32{2, 3}}}},
	)
	now.Groups = []source.Group{{Name: "g", Coordinator: 3}, {Name: "h", Coordinator: 2}}
	got := RealImpact(now, before, 1)
	if got.Offline != 1 || got.UnderMinISR != 1 || got.LeadersMoved != 2 || got.BeforeMissing {
		t.Fatalf("%+v", got)
	}
	if len(got.Coordinated) != 1 || got.Coordinated[0] != (CoordinatedGroup{Group: "g", Now: 3, Moved: true}) {
		t.Errorf("coordinated: %+v", got.Coordinated)
	}
	// Without the cluster before: the state of now, flagged, and nothing about leaders or coordinators.
	m := RealImpact(now, nil, 1)
	if !m.BeforeMissing || m.Offline != 1 || m.UnderMinISR != 1 || m.LeadersMoved != 0 || len(m.Coordinated) != 0 {
		t.Errorf("before missing: %+v", m)
	}
}

func TestReturnedBrokerCountsWhatIsNotBackAndTheLeadersItLost(t *testing.T) {
	before := impactTopo(source.Topic{Name: "t", MinISR: 1, Partitions: []source.Partition{
		{ID: 0, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1, 2}},
		{ID: 1, Leader: 1, Replicas: []int32{2, 1}, ISR: []int32{2, 1}},
		{ID: 2, Leader: 2, Replicas: []int32{2, 1}, ISR: []int32{2, 1}},
	}})
	now := impactTopo(source.Topic{Name: "t", MinISR: 1, Partitions: []source.Partition{
		{ID: 0, Leader: 2, Replicas: []int32{1, 2}, ISR: []int32{2, 1}},
		{ID: 1, Leader: 2, Replicas: []int32{2, 1}, ISR: []int32{2}},
		{ID: 2, Leader: 2, Replicas: []int32{2, 1}, ISR: []int32{2}},
	}})
	r := ReturnedBroker(now, before, 1, 100, 200)
	if r.OutOfISR != 2 || r.LeadersLost != 2 || r.Preferred != 1 || r.LeftAt != 100 || r.JoinedAt != 200 {
		t.Fatalf("%+v", r)
	}
	if r := ReturnedBroker(now, nil, 1, 100, 200); r.OutOfISR != 2 || r.LeadersLost != 0 {
		t.Errorf("before missing: %+v", r)
	}
}
