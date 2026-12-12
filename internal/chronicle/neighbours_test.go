package chronicle

import (
	"fmt"
	"testing"

	"koncierge/internal/source"
)

func topo() *source.Topology {
	return &source.Topology{
		Topics: []source.Topic{
			{Name: "audit", Partitions: []source.Partition{{ID: 0, Leader: 3, Replicas: []int32{3}}}},
			{Name: "orders", Partitions: []source.Partition{{ID: 0, Leader: 1, Replicas: []int32{1, 2}}, {ID: 1, Leader: 10, Replicas: []int32{10, 2}}}},
		},
		Groups: []source.Group{
			{Name: "billing", Coordinator: 3, Members: []source.Member{{Assigned: map[string][]int32{"orders": {0}}}}},
			{Name: "idle", Coordinator: 1},
		},
	}
}

func TestNeighboursOfATopic(t *testing.T) {
	near, more := Neighbours(topo(), Object{KindTopic, "orders"})
	var got []string
	for _, n := range near {
		got = append(got, fmt.Sprintf("%s/%s/%s", n.Kind, n.Name, n.Relation))
	}
	want := []string{"broker/1/leads", "broker/2/hosted_by", "broker/10/leads", "group/billing/read_by"}
	if fmt.Sprint(got) != fmt.Sprint(want) || more != 0 {
		t.Errorf("got %v (+%d), want %v", got, more, want)
	}
}

func TestNeighboursOfAGroup(t *testing.T) {
	near, _ := Neighbours(topo(), Object{KindGroup, "billing"})
	var got []string
	for _, n := range near {
		got = append(got, fmt.Sprintf("%s/%s/%s", n.Kind, n.Name, n.Relation))
	}
	// Only partition 0 is assigned: broker 10 (partition 1) is not a neighbour, and "audit" is not read.
	want := []string{"broker/1/leads", "broker/3/coordinates", "topic/orders/reads"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestNeighboursAreBoundedAndCounted(t *testing.T) {
	tp := &source.Topology{}
	var parts []source.Partition
	for i := 0; i < MaxNear+37; i++ {
		parts = append(parts, source.Partition{ID: int32(i), Leader: int32(i), Replicas: []int32{int32(i)}})
	}
	tp.Topics = []source.Topic{{Name: "big", Partitions: parts}}
	near, more := Neighbours(tp, Object{KindTopic, "big"})
	if len(near) != MaxNear || more != 37 {
		t.Errorf("kept %d, left out %d", len(near), more)
	}
	if n, m := Neighbours(nil, Object{KindTopic, "x"}); n != nil || m != 0 {
		t.Errorf("no topology: %v %d", n, m)
	}
	if n, _ := Neighbours(topo(), Object{KindBroker, "1"}); len(n) != 0 {
		t.Errorf("a broker has no neighbour here: %v", n)
	}
}
