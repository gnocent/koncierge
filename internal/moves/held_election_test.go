package moves

import (
	"testing"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// F3a review 2, N5: an election alone names the replicas it keeps; only its first one has to be alive to be elected. A follower
// that is down must not hold the item.
func TestHeldTestsOnlyTheFirstOfAnElectionAlone(t *testing.T) {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1}, {ID: 2}}}
	elect := store.MoveItem{Topic: "t", Partition: 0, Before: []int32{2, 1, 3}, After: []int32{2, 1, 3}}
	ready, _, why := held(topo, []store.MoveItem{elect}, nil)
	if len(ready) != 1 || why != "" {
		t.Errorf("a follower down holds an election: ready=%d why=%q", len(ready), why)
	}
	first := store.MoveItem{Topic: "t", Partition: 1, Before: []int32{3, 1, 2}, After: []int32{3, 1, 2}}
	if ready, _, why = held(topo, []store.MoveItem{first}, nil); len(ready) != 0 || why != ReasonBrokerLost+":3" {
		t.Errorf("a first replica down must hold: ready=%d why=%q", len(ready), why)
	}
	reorder := store.MoveItem{Topic: "t", Partition: 2, Before: []int32{1, 2, 3}, After: []int32{2, 1, 3}}
	if ready, _, _ = held(topo, []store.MoveItem{reorder}, nil); len(ready) != 0 {
		t.Errorf("a reordering names all its replicas: ready=%d", len(ready))
	}
}
