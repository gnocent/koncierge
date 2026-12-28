package diag

import (
	"testing"

	"koncierge/internal/source"
)

func TestPlaceTopics(t *testing.T) {
	part := func(p int32, leader int32, replicas ...int32) source.Partition {
		return source.Partition{ID: p, Leader: leader, Replicas: replicas, ISR: replicas}
	}
	topo := &source.Topology{
		Brokers: []source.Broker{{ID: 1, Host: "h1", Rack: "a"}, {ID: 2, Host: "h2", Rack: "a"}, {ID: 3, Host: "h3", Rack: "b"}},
		Topics: []source.Topic{
			{Name: "x.one", Partitions: []source.Partition{part(0, 1, 1, 2), part(1, 1, 1, 3), part(2, 2, 2, 1)}},
			{Name: "y.two", Partitions: []source.Partition{part(0, 1, 1, 3)}},
			{Name: "z.sized-not", Partitions: []source.Partition{part(0, 3, 3, 1), part(1, 3, 3, 1)}},
		},
		ReplicaSizes: []source.ReplicaSize{
			{Broker: 1, Topic: "x.one", Partition: 0, Size: 10}, {Broker: 1, Topic: "x.one", Partition: 1, Size: 20},
			{Broker: 1, Topic: "x.one", Partition: 2, Size: 30}, {Broker: 1, Topic: "y.two", Partition: 0, Size: 500},
			{Broker: 1, Topic: "z.sized-not", Partition: 0, Size: 1},
		},
	}
	family := func(name string) string { return name[:1] }
	in := Input{Topology: topo}
	get := func(scope, name, by string, top int) []PlaceBroker {
		t.Helper()
		v, ok := PlaceTopics(in, scope, name, by, top, family)
		if !ok {
			t.Fatalf("%s %s not found", scope, name)
		}
		return v.Brokers
	}

	one := get(ScopeBroker, "1", PlaceByLed, 2)[0]
	want := []PlaceTopic{{Name: "x.one", Family: "x", Led: 2, Copies: 1, Bytes: 60}, {Name: "y.two", Family: "y", Led: 1, Bytes: 500}}
	if one.ID != 1 || one.TopicsTotal != 3 || len(one.Topics) != 2 || one.Topics[0] != want[0] || one.Topics[1] != want[1] {
		t.Errorf("by led: %+v", one)
	}
	if got := get(ScopeBroker, "1", PlaceByBytes, 1)[0].Topics[0].Name; got != "y.two" {
		t.Errorf("by bytes: %s", got)
	}
	// A size is missing for one replica: the topic's is not known.
	if got := get(ScopeBroker, "1", PlaceByCopies, 1)[0].Topics[0]; got.Name != "z.sized-not" || got.Copies != 2 || got.Bytes != -1 {
		t.Errorf("by copies: %+v", got)
	}
	if got := get(ScopeRack, "a", PlaceByLed, 0); len(got) != 2 || got[1].ID != 2 || got[1].TopicsTotal != 1 || len(got[1].Topics) != 0 {
		t.Errorf("rack a: %+v", got)
	}
	if got := get(ScopeMachine, "h3", PlaceByLed, 3); len(got) != 1 || got[0].ID != 3 {
		t.Errorf("machine h3: %+v", got)
	}
	if got := get(ScopeCluster, "", PlaceByLed, 3); len(got) != 3 {
		t.Errorf("cluster: %+v", got)
	}
	if _, ok := PlaceTopics(in, ScopeRack, "none", PlaceByLed, 3, family); ok {
		t.Error("an unknown rack is found")
	}
}
