package diag

import (
	"testing"

	"koncierge/internal/source"
)

// The stop of broker 1: "bad" is already under its minimum without a copy there, "kept" only loses a copy, "tips" falls
// under its minimum, whose value is not read for "kept".
func TestExposeTopicsHit(t *testing.T) {
	part := func(isr ...int32) []source.Partition {
		return []source.Partition{{Leader: isr[0], Replicas: isr, ISR: isr}}
	}
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1}, {ID: 2}, {ID: 3}}, Topics: []source.Topic{
		{Name: "bad", MinISR: 3, Partitions: part(2, 3)},
		{Name: "kept", Partitions: part(1, 2, 3)},
		{Name: "tips", MinISR: 2, Partitions: part(1, 2)},
	}}
	e, ok := Expose(Input{Topology: topo}, ScopeBroker, "1")
	if !ok || e.TopicsHit != 2 || e.TopicsLost != 1 || e.TopicsTotal != 3 || e.MinUnknown != 1 || len(e.Topics) != 2 || e.Topics[0].Name != "tips" {
		t.Errorf("hit %d lost %d total %d unknown %d topics %+v", e.TopicsHit, e.TopicsLost, e.TopicsTotal, e.MinUnknown, e.Topics)
	}
	all := ExposeAll(Input{Topology: topo}).Brokers[0]
	if all.TopicsHit != 2 || all.TopicsLost != 1 || all.TopicsTotal != 3 || all.MinUnknown != 1 {
		t.Errorf("all: hit %d lost %d total %d unknown %d", all.TopicsHit, all.TopicsLost, all.TopicsTotal, all.MinUnknown)
	}
}

func TestExchangesGone(t *testing.T) {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1, Rack: "a"}}, Topics: []source.Topic{
		{Name: "t", Partitions: []source.Partition{{ID: 0, Leader: 1}, {ID: 1, Leader: -1}}},
	}}
	out := Exchanges(ExchangeInput{Topology: topo, Gone: []ExchangeGone{{2, "a"}, {3, "b"}},
		Produced: func(string, int32) (float64, bool) { return 0, true },
		PerMsg:   func(string) (float64, bool) { return 0, false }, NoBytesInNone: true,
		Family: func(s string) string { return s }, State: func(string) string { return "" }})
	if out.Total.Leaderless != 1 || out.Total.InUnmeasured != 0 || out.Total.In == nil {
		t.Errorf("total %+v", out.Total)
	}
	if len(out.Racks) != 2 || out.Racks[0].Absent || !out.Racks[1].Absent || out.Racks[1].Rate != nil {
		t.Fatalf("racks %+v", out.Racks)
	}
	if b := out.Racks[0].Brokers; len(b) != 2 || !b[1].Absent || b[1].Rate != nil {
		t.Errorf("brokers %+v", b)
	}
}
