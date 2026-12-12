package diag

import (
	"slices"
	"strconv"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/model"
	"koncierge/internal/source"
)

func TestReplicaLinks(t *testing.T) {
	part := func(id, leader int32, replicas, isr []int32, offline ...int32) source.Partition {
		return source.Partition{ID: id, Leader: leader, Replicas: replicas, ISR: isr, Offline: offline}
	}
	topic := func(parts ...source.Partition) []*source.Topic {
		return []*source.Topic{{Name: "t", Partitions: parts}}
	}
	racks := map[int32]string{1: "a", 2: "a", 3: "b"}
	rate10 := func(string) (float64, bool) { return 10, true }
	unknown := func(string) (float64, bool) { return 0, false }
	all := []int32{1, 2, 3}

	cases := []struct {
		name   string
		topics []*source.Topic
		rate   func(string) (float64, bool)
		racks  map[int32]string
		want   ReplicaFlow
	}{
		{"one partition, three replicas", topic(part(0, 1, all, all)), rate10, racks, ReplicaFlow{
			Brokers: []ReplicaLink{{From: "1", To: "2", Rate: 10, Partitions: 1}, {From: "1", To: "3", Rate: 10, Partitions: 1}},
			Racks:   []ReplicaLink{{From: "a", To: "a", Rate: 10, Partitions: 1}, {From: "a", To: "b", Rate: 10, Partitions: 1}},
		}},
		{"two partitions share a link, the topic rate is shared", topic(part(0, 1, []int32{1, 2}, []int32{1, 2}), part(1, 1, []int32{1, 2}, []int32{1, 2})), rate10, racks, ReplicaFlow{
			Brokers: []ReplicaLink{{From: "1", To: "2", Rate: 10, Partitions: 2}},
			Racks:   []ReplicaLink{{From: "a", To: "a", Rate: 10, Partitions: 2}},
		}},
		{"a follower out of the ISR still copies, and is counted; an offline one does not", topic(part(0, 1, all, []int32{1, 3}), part(1, 1, all, []int32{1, 2, 3}, 3)), rate10, racks, ReplicaFlow{
			Brokers: []ReplicaLink{{From: "1", To: "2", Rate: 10, Partitions: 2, OutOfSync: 1}, {From: "1", To: "3", Rate: 5, Partitions: 1}},
			Racks:   []ReplicaLink{{From: "a", To: "a", Rate: 10, Partitions: 2, OutOfSync: 1}, {From: "a", To: "b", Rate: 5, Partitions: 1}},
		}},
		{"a broker without a rack is in the rack of the empty name", topic(part(0, 3, all, all)), rate10, map[int32]string{1: "a"}, ReplicaFlow{
			Brokers: []ReplicaLink{{From: "3", To: "1", Rate: 10, Partitions: 1}, {From: "3", To: "2", Rate: 10, Partitions: 1}},
			Racks:   []ReplicaLink{{From: "", To: "", Rate: 10, Partitions: 1}, {From: "", To: "a", Rate: 10, Partitions: 1}},
		}},
		{"no rate known: the links exist, at 0, and say so", topic(part(0, 1, []int32{1, 2}, []int32{1, 2})), unknown, racks, ReplicaFlow{
			Brokers: []ReplicaLink{{From: "1", To: "2", Partitions: 1, Unmeasured: 1}},
			Racks:   []ReplicaLink{{From: "a", To: "a", Partitions: 1, Unmeasured: 1}},
		}},
		{"a partition without a leader carries nothing", topic(part(0, -1, all, nil)), rate10, racks, ReplicaFlow{Brokers: []ReplicaLink{}, Racks: []ReplicaLink{}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ReplicaLinks(c.topics, c.rate, c.racks)
			if !slices.Equal(got.Brokers, c.want.Brokers) || !slices.Equal(got.Racks, c.want.Racks) {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

// v34 P2 b13b: at the level of the cluster, asking for a broker puts the middle stage at the level of the brokers; without it, the racks stay.
func TestFlowBrokerLevelForOneBroker(t *testing.T) {
	in, _ := simInput(t, "showcase3")
	f := model.NewFamilies(config.Families{})
	base := FlowQuery{View: ViewPhysical, Replication: true}
	racks := BuildFlow(in, f, base)
	for _, n := range racks.Brokers {
		if n.Kind != NodeRack {
			t.Fatalf("without a broker the middle stage is by rack: %+v", n)
		}
	}
	id := strconv.Itoa(int(in.Topology.Brokers[0].ID))
	q := base
	q.Broker = id
	fl := BuildFlow(in, f, q)
	self := "b:" + id
	if len(fl.Brokers) == 0 {
		t.Fatal("no broker in the middle stage")
	}
	for _, n := range fl.Brokers {
		if n.Kind != NodeBroker {
			t.Fatalf("with a broker the middle stage is by broker: %+v", n)
		}
	}
	kinds := map[string]int{}
	for _, l := range fl.Links {
		if l.Kind == LinkReplica && l.Source != self && l.Target != self {
			t.Errorf("a replication link that does not touch the broker: %+v", l)
		}
		if l.Source == self || l.Target == self {
			kinds[l.Kind]++
		}
	}
	if kinds[LinkLeader] == 0 || kinds[LinkReplica] == 0 {
		t.Errorf("the broker is touched by leader and replication links: %v", kinds)
	}
}
