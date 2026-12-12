package sim

import (
	"context"
	"testing"

	"koncierge/internal/clock"
	"koncierge/internal/source"
)

// The producers of the simulator: one per four partitions and one more, while
// the topic has a rate; those of a family share their IDs.
func TestProducers(t *testing.T) {
	c, err := New("large", clock.NewManual(t0))
	if err != nil {
		t.Fatal(err)
	}
	topo, err := c.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var a, b string
	for _, tp := range topo.Topics {
		if len(tp.Partitions) == 12 && a == "" {
			a = tp.Name
		}
	}
	for _, tp := range topo.Topics {
		if tp.Name != a && tp.Name[:len(tp.Name)-6] == a[:len(a)-6] {
			b = tp.Name
			break
		}
	}
	byPart, err := c.Producers(context.Background(), []string{a, b, "nope"})
	if err != nil {
		t.Fatal(err)
	}
	got := source.ProducerIDs(byPart)
	if len(got[a]) != 4 || len(got) != 2 {
		t.Fatalf("%s: %v", a, got)
	}
	if got[b][0] != got[a][0] {
		t.Errorf("a family shares its producers: %v %v", got[a], got[b])
	}

	s := NewSpec(Spec{Topics: []TopicSpec{{Name: "quiet", Partitions: 3, Messages: 10}, {Name: "busy", Partitions: 3, RateMsgsPerSec: 5, Producers: 2}}}, clock.NewManual(t0))
	byPart, _ = s.Producers(context.Background(), []string{"quiet", "busy"})
	got = source.ProducerIDs(byPart)
	if q, ok := got["quiet"]; !ok || len(q) != 0 || len(got["busy"]) != 2 || got["busy"][0] == got["busy"][1] {
		t.Errorf("quiet and busy: %v", got)
	}
}

// Every member declares a rack, and the brokers of a preset that asks for it
// let consumers read in their rack.
func TestRacksOfTheMembers(t *testing.T) {
	c, err := New("demo", clock.NewManual(t0))
	if err != nil {
		t.Fatal(err)
	}
	topo, err := c.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	g := topo.Group("billing")
	if g == nil || len(g.Members) != 2 || g.Members[0].Rack == "" || g.Members[0].Rack == g.Members[1].Rack {
		t.Errorf("billing: %+v", g)
	}
	if got := topo.Brokers[0].Config["replica.selector.class"]; got != source.RackAwareSelector {
		t.Errorf("selector: %q", got)
	}
	small, _ := New("small", clock.NewManual(t0))
	topo, _ = small.Topology(context.Background())
	if got, ok := topo.Brokers[0].Config["replica.selector.class"]; ok {
		t.Errorf("the bench keeps Kafka's default: %q", got)
	}
}

// The producers of the simulator are told by partition: three producers over three
// partitions are one each, a quiet topic answers every partition with none.
func TestProducersByPartition(t *testing.T) {
	s := NewSpec(Spec{Topics: []TopicSpec{{Name: "quiet", Partitions: 3, Messages: 10}, {Name: "busy", Partitions: 3, RateMsgsPerSec: 5, Producers: 3}}}, clock.NewManual(t0))
	got, err := s.Producers(context.Background(), []string{"quiet", "busy"})
	if err != nil {
		t.Fatal(err)
	}
	for p := range int32(3) {
		if b := got["busy"][p]; b.Unknown || len(b.Active) != 1 || b.OpenTxn != -1 {
			t.Errorf("busy/%d: %+v", p, b)
		}
		if q, ok := got["quiet"][p]; !ok || q.Unknown || len(q.Active) != 0 || q.OpenTxn != -1 {
			t.Errorf("quiet/%d: %+v", p, q)
		}
	}
}
