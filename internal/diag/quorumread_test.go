package diag

import (
	"testing"

	"koncierge/internal/source"
)

// A KRaft quorum not read, and topics whose partitions are not read, are said by both exposures.
func TestExposureUnread(t *testing.T) {
	in := exposureInput(source.Partition{ID: 0, Leader: 0, Replicas: []int32{0, 1, 2}, ISR: []int32{0, 1, 2}})
	in.Topology.Topics = append(in.Topology.Topics, source.Topic{Name: "u", Err: "not checked"}, source.Topic{Name: "v", Err: "undescribable"})
	all := ExposeAll(in)
	if e, _ := Expose(in, ScopeRack, "a"); e.QuorumUnread || e.TopicsUnread != 2 || all.Racks[0].QuorumUnread || all.Racks[0].TopicsUnread != 2 {
		t.Errorf("ZooKeeper: %+v, %+v", e, all.Racks[0])
	}
	for i := range in.Topology.Brokers {
		in.Topology.Brokers[i].Config = map[string]string{"process.roles": "broker"}
	}
	all = ExposeAll(in)
	if e, _ := Expose(in, ScopeRack, "a"); !e.QuorumUnread || !all.Racks[0].QuorumUnread || !all.Machines[0].QuorumUnread {
		t.Errorf("rack: %+v", e)
	}
	if e, _ := Expose(in, ScopeBroker, "1"); e.QuorumUnread || all.Brokers[1].QuorumUnread {
		t.Errorf("a broker that is no controller: %+v", e)
	}
	in.Topology.Brokers[0].Config["process.roles"] = "broker,controller"
	if e, _ := Expose(in, ScopeBroker, "1"); !e.QuorumUnread {
		t.Errorf("combined: %+v", e)
	}
}

// A partition offline already, with a replica still said in sync elsewhere, counts its topic.
func TestExposureOfflineBeforeAffects(t *testing.T) {
	in := exposureInput(source.Partition{ID: 0, Leader: -1, Replicas: []int32{2}, ISR: []int32{2}})
	in.Topology.Topics[0].MinISR = 1
	e, _ := Expose(in, ScopeBroker, "1")
	if all := ExposeAll(in); e.TopicsTotal != 1 || all.Brokers[1].TopicsTotal != 1 {
		t.Errorf("%d %d", e.TopicsTotal, all.Brokers[1].TopicsTotal)
	}
}

// The impact of a broker sums its own topics, and says the minimum that is not read.
func TestImpactOwnTopics(t *testing.T) {
	in := exposureInput(source.Partition{ID: 0, Leader: 0, Replicas: []int32{0, 1}, ISR: []int32{0, 1}})
	in.Topology.Topics[0].MinISR = 0
	in.Topology.Topics = append(in.Topology.Topics, source.Topic{Name: "o", MinISR: 2, Partitions: []source.Partition{
		{ID: 0, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1}},
		{ID: 1, Leader: -1, Replicas: []int32{2}, ISR: []int32{}},
	}})
	i, _ := PotentialImpact(in, 0, nil)
	if i.Offline != 0 || i.UnderMinISR != 0 || i.MinUnknown != 1 {
		t.Errorf("%+v", i)
	}
}

// A real impact says the minimum that is not read too.
func TestRealImpactMinUnknown(t *testing.T) {
	in := exposureInput(source.Partition{ID: 0, Leader: 1, Replicas: []int32{0, 1}, ISR: []int32{1}})
	in.Topology.Topics[0].MinISR = 0
	if i := RealImpact(in.Topology, nil, 0); i.MinUnknown != 1 {
		t.Errorf("%+v", i)
	}
}
