package placement

import (
	"math/rand"
	"slices"
	"testing"
)

// received lists, for every move, the brokers that gain a copy.
func received(moves []Move) map[int32]int {
	out := map[int32]int{}
	for _, m := range moves {
		for _, id := range m.To {
			if !slices.Contains(m.From, id) {
				out[id]++
			}
		}
	}
	return out
}

// capped marks the brokers that the ids name, and gives the set.
func capped(brokers []Broker, ids ...int32) map[int32]bool {
	out := map[int32]bool{}
	for i := range brokers {
		if slices.Contains(ids, brokers[i].ID) {
			brokers[i].Capped = true
			out[brokers[i].ID] = true
		}
	}
	return out
}

// A broker over a ceiling receives nothing from a rebalance, though it is the lightest, and it
// may still lose what it holds.
func TestRebalanceNeverSendsACopyToACappedBroker(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	brokers := bank(3)
	// A third of the brokers of each rack hold everything: the others are empty, the lightest.
	parts := random(r, brokers, 3000, 0.34)
	free, _ := Rebalance(Cluster{Brokers: slices.Clone(brokers), Partitions: parts})
	var empty []int32
	for id := range received(free) {
		empty = append(empty, id)
	}
	if len(empty) == 0 {
		t.Fatal("control: the empty brokers receive nothing without a ceiling")
	}
	// The first empty broker of each rack is over its ceiling.
	var over []int32
	for _, rack := range []string{"dc0", "dc1", "dc2"} {
		for _, id := range slices.Sorted(slices.Values(empty)) {
			if slices.Contains(inRack(brokers, rack), id) {
				over = append(over, id)
				break
			}
		}
	}
	c := Cluster{Brokers: slices.Clone(brokers), Partitions: parts}
	set := capped(c.Brokers, over...)
	moves, refused := Rebalance(c)
	if len(refused) != 0 {
		t.Fatalf("%+v", refused[:1])
	}
	checkMoves(t, c, moves)
	if len(moves) == 0 {
		t.Fatal("no move: the other brokers still level out")
	}
	for id := range received(moves) {
		if set[id] {
			t.Fatalf("broker %d is over its ceiling and receives a copy", id)
		}
	}
}

// A broker over a ceiling that holds the data is a source: the rebalance relieves it.
func TestRebalanceRelievesACappedBroker(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	brokers := bank(3)
	parts := random(r, brokers, 3000, 0.34)
	// The broker that holds the most.
	held := map[int32]int{}
	for _, p := range parts {
		for _, id := range p.Replicas {
			held[id]++
		}
	}
	var busiest int32
	for id, n := range held {
		if n > held[busiest] {
			busiest = id
		}
	}
	c := Cluster{Brokers: slices.Clone(brokers), Partitions: parts}
	capped(c.Brokers, busiest)
	moves, _ := Rebalance(c)
	lost := 0
	for _, m := range moves {
		if slices.Contains(m.From, busiest) && !slices.Contains(m.To, busiest) {
			lost++
		}
	}
	if lost == 0 {
		t.Errorf("the busiest broker %d keeps all its copies", busiest)
	}
	if got := received(moves)[busiest]; got != 0 {
		t.Errorf("the broker over its ceiling receives %d copies", got)
	}
}

// A drain does not go to the brokers over a ceiling, and fills the others.
func TestDrainNeverSendsACopyToACappedBroker(t *testing.T) {
	for seed := range int64(10) {
		r := rand.New(rand.NewSource(seed))
		brokers := bank(3)
		c := Cluster{Brokers: slices.Clone(brokers), Partitions: random(r, brokers, 400, 1)}
		// The drained broker is in dc0; two of its neighbours in the rack are over a ceiling.
		inDC0 := inRack(brokers, "dc0")
		drained := inDC0[0]
		set := capped(c.Brokers, inDC0[1], inDC0[5], inRack(brokers, "dc1")[2])
		moves, refused := Drain(c, drained)
		if len(refused) != 0 {
			t.Fatalf("seed %d: %+v", seed, refused[:1])
		}
		checkMoves(t, c, moves)
		for id := range received(moves) {
			if set[id] {
				t.Fatalf("seed %d: broker %d is over its ceiling and receives a copy", seed, id)
			}
		}
		for _, p := range apply(c, moves).Partitions {
			if slices.Contains(p.Replicas, drained) {
				t.Fatalf("seed %d: %s/%d stays on %d", seed, p.Topic, p.ID, drained)
			}
		}
	}
}

// A drain whose only destinations are over a ceiling has no plan: it refuses, and moves nothing to them.
func TestDrainRefusesWhenTheCeilingLeavesNoPlace(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	brokers := bank(2)
	c := Cluster{Brokers: slices.Clone(brokers), Partitions: random(r, brokers, 60, 1)}
	rack := inRack(brokers, "dc0")
	drained := rack[0]
	// With a copy per rack, a copy of dc0 stays in dc0: all the others of the rack are over.
	set := capped(c.Brokers, rack[1:]...)
	moves, refused := Drain(c, drained)
	if len(refused) == 0 {
		t.Fatal("nothing refused, though no broker of the rack can receive")
	}
	for _, f := range refused {
		if f.Reason != ReasonNoBroker {
			t.Errorf("%s/%d: %s", f.Topic, f.Partition, f.Reason)
		}
	}
	if got := received(moves); len(got) != 0 {
		for id := range got {
			if set[id] {
				t.Errorf("broker %d is over its ceiling and receives a copy", id)
			}
		}
	}
	checkMoves(t, c, moves, drained)
}

// A rebalance that must replace a lost broker in a rack whose other brokers are over a ceiling
// refuses that partition, and invents no place for it.
func TestRebalanceRefusesWhatOnlyACappedBrokerCouldTake(t *testing.T) {
	brokers := bank(1) // one host of 4 brokers per rack
	rack := inRack(brokers, "dc0")
	brokers[0].Lost = true
	c := Cluster{Brokers: brokers, Partitions: []Partition{{Topic: "t", Replicas: []int32{rack[0], 5, 9}, Leader: 5, Size: 10}}}
	capped(c.Brokers, rack[1:]...)
	moves, refused := Rebalance(c)
	if len(refused) != 1 || refused[0].Reason != ReasonNoBroker {
		t.Fatalf("refused %+v, moves %+v", refused, moves)
	}
	for _, m := range moves {
		if m.Topic == "t" && !slices.Equal(m.To, m.From) && !legal(c, m.To) {
			t.Errorf("an illegal placement: %v", m.To)
		}
	}
	// Without the ceiling the same cluster has a place.
	for i := range c.Brokers {
		c.Brokers[i].Capped = false
	}
	if _, refused := Rebalance(c); len(refused) != 0 {
		t.Fatalf("control: %+v", refused)
	}
}
