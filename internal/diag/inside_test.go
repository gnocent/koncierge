package diag

import (
	"testing"

	"koncierge/internal/source"
)

func insTopo(parts map[string][][]int32) *source.Topology { // topic -> partitions [leader, followers...]
	t := &source.Topology{}
	for name, ps := range parts {
		tp := source.Topic{Name: name}
		for i, r := range ps {
			tp.Partitions = append(tp.Partitions, source.Partition{ID: int32(i), Leader: r[0], Replicas: r, ISR: r})
		}
		t.Topics = append(t.Topics, tp)
	}
	return t
}

func insSizes(m map[string]int64, estimated bool) SizeFunc {
	return func(topic string, p int32) (int64, bool, bool) {
		b, ok := m[source.PartitionKey(topic, p)]
		return b, ok, estimated && ok
	}
}

func insTopic(in Inside, name string) InsideTopic {
	for _, t := range in.Topics {
		if t.Topic == name {
			return t
		}
	}
	return InsideTopic{}
}

func TestBrokerInsideSharesAddUpTo100(t *testing.T) {
	now := insTopo(map[string][][]int32{"a": {{1, 2}, {2, 1}}, "b": {{1, 2}}, "c": {{2, 3}}})
	in := BrokerInside(now, nil, insSizes(map[string]int64{"a/0": 600, "a/1": 100, "b/0": 300, "c/0": 999}, false), nil, 1)
	var sum float64
	for _, tp := range in.Topics {
		sum += tp.Share
	}
	if sum < 99.999 || sum > 100.001 || in.Total != 1000 || len(in.Topics) != 2 || in.Topics[0].Topic != "a" || in.Topics[0].Share != 70 {
		t.Fatalf("shares %+v total %d", in.Topics, in.Total)
	}
	if a := insTopic(in, "a"); a.Replicas != 2 || a.Led != 1 || a.Change != "" || a.Growth != nil {
		t.Fatalf("a = %+v", a)
	}
}

func TestBrokerInsideArrivalDepartureAndALeaderThatArrives(t *testing.T) {
	then := insTopo(map[string][][]int32{"stay": {{2, 1}}, "left": {{1, 2}}, "grows": {{1, 2}}, "small": {{1, 2}}})
	now := insTopo(map[string][][]int32{"stay": {{1, 2}}, "new": {{1, 2}}, "grows": {{1, 2}}, "small": {{1, 2}}})
	sThen := insSizes(map[string]int64{"stay/0": 100, "left/0": 100, "grows/0": 100, "small/0": 700}, true)
	sNow := insSizes(map[string]int64{"stay/0": 100, "new/0": 100, "grows/0": 600, "small/0": 700}, true)
	in := BrokerInside(now, then, sNow, sThen, 1)
	for name, want := range map[string]string{"new": InsideArrived, "left": InsideGone, "grows": InsideGrew, "small": InsideShrank} {
		if got := insTopic(in, name).Change; got != want {
			t.Errorf("%s: change %q, want %q", name, got, want)
		}
	}
	if s := insTopic(in, "stay"); s.Change != InsideShrank || !s.LedArrived {
		// stay: 100/1500 now against 100/1000 before: 6.7 against 10, a move of 3.3 points, and it became leader.
		t.Errorf("stay = %+v", s)
	}
	if g := insTopic(in, "grows"); !g.Estimated || g.Growth == nil || *g.Growth != 500 || int(g.GrowthShare) != 83 {
		t.Errorf("grows = %+v", g)
	}
	if insTopic(in, "left").Replicas != 0 || insTopic(in, "left").ReplicasBefore != 1 {
		t.Errorf("left = %+v", insTopic(in, "left"))
	}
}

func TestBrokerInsideNegativeGrowthIsKeptApartAndUnknownIsNeverZero(t *testing.T) {
	topo := insTopo(map[string][][]int32{"a": {{1, 2}}, "b": {{1, 2}}, "c": {{1, 2}}})
	sThen := insSizes(map[string]int64{"a/0": 500, "b/0": 100, "c/0": 100}, false)
	sNow := insSizes(map[string]int64{"a/0": 200, "b/0": 300}, false) // c: not read now
	in := BrokerInside(topo, topo, sNow, sThen, 1)
	if in.Grown != 200 || in.Shrunk != -300 || in.Unknown != 1 {
		t.Fatalf("grown %d shrunk %d unknown %d", in.Grown, in.Shrunk, in.Unknown)
	}
	if c := insTopic(in, "c"); c.Unknown != 1 || c.Growth != nil || c.Bytes != 0 {
		t.Fatalf("c = %+v", c)
	}
	if b := insTopic(in, "b"); b.GrowthShare != 100 {
		t.Fatalf("b = %+v", b)
	}
}

func TestBrokerInsideWithoutThenHasNoComparison(t *testing.T) {
	topo := insTopo(map[string][][]int32{"a": {{1, 2}}})
	in := BrokerInside(topo, nil, insSizes(map[string]int64{"a/0": 5}, false), nil, 1)
	if a := insTopic(in, "a"); a.Change != "" || a.Growth != nil || a.ReplicasBefore != 0 {
		t.Fatalf("a = %+v", a)
	}
	if in2 := BrokerInside(topo, topo, nil, nil, 1); in2.Unknown != 1 || in2.Total != 0 {
		t.Fatalf("no sizes: %+v", in2)
	}
}

func TestLargestTopicsFromTheLastReading(t *testing.T) {
	tp := &source.Topology{ReplicaSizes: []source.ReplicaSize{
		{Topic: "a", Partition: 0, Broker: 1, Size: 300}, {Topic: "a", Partition: 1, Broker: 1, Size: 300},
		{Topic: "b", Partition: 0, Broker: 1, Size: 400}, {Topic: "c", Partition: 0, Broker: 2, Size: 9999},
	}}
	got := LargestTopics(tp, 1, 1)
	if len(got) != 1 || got[0].Topic != "a" || got[0].Bytes != 600 || got[0].Replicas != 2 || got[0].Share != 60 {
		t.Fatalf("got %+v", got)
	}
	if len(LargestTopics(&source.Topology{}, 1, 5)) != 0 {
		t.Fatal("a topology without sizes has no largest topic")
	}
}

func TestBrokerWriteCountsTheLeadersAndSaysUnknownNeverZero(t *testing.T) {
	load := func(topic string, p, leader int32, msgs, bytes float64, replicas ...int32) PartitionLoad {
		return PartitionLoad{Topic: topic, Partition: p, Leader: leader, Replicas: replicas, MsgIn: msgs, BytesIn: bytes}
	}
	now := []PartitionLoad{load("a", 0, 1, 30, 300, 1, 2), load("a", 1, 2, 999, 9, 2, 1), load("b", 0, 1, 70, -1, 1, 2), load("new", 0, 1, 0, 0, 1)}
	then := []PartitionLoad{load("a", 0, 1, 10, 100, 1, 2), load("a", 1, 1, 10, 100, 2, 1), load("b", 0, 2, 90, 900, 2, 1)}
	w := BrokerWrite(now, then, 1, false, true)
	if w.Total != 100 || len(w.Rows) != 3 || w.Topics[0].Topic != "b" || w.Topics[0].Share != 70 {
		t.Fatalf("msgs: %+v", w)
	}
	by := map[string]WriteTopic{}
	for _, tp := range w.Topics {
		by[tp.Topic] = tp
	}
	if by["new"].Change != InsideArrived || by["a"].LedArrived {
		t.Errorf("changes: %+v", by)
	}
	// b: the broker held a replica of it before without leading it: not an arrival, it became its leader.
	if by["b"].Change == InsideArrived || !by["b"].LedArrived {
		t.Errorf("b should be a leader that arrives: %+v", by["b"])
	}
	// A partition led without a rate at either of the two dates is counted, once.
	if w.Unknown != 0 {
		t.Errorf("all measured: %d", w.Unknown)
	}
	gap := []PartitionLoad{load("a", 0, 1, -1, -1, 1, 2), load("b", 0, 1, -1, -1, 1, 2), load("c", 0, 2, -1, -1, 2, 1)}
	if n := BrokerWrite(now, gap, 1, false, true).Unknown; n != 2 {
		t.Errorf("unknown before: %d", n)
	}
	if n := BrokerWrite(now, gap, 1, true, true).Unknown; n != 2 {
		t.Errorf("unknown at either date: %d", n)
	}
	bw := BrokerWrite(now, nil, 1, true, false)
	if bw.Total != 300 {
		t.Fatalf("bytes: %+v", bw)
	}
	for _, tp := range bw.Topics {
		if tp.Topic == "b" && (tp.Unknown != 1 || tp.Rate != 0) {
			t.Errorf("b in bytes: %+v", tp)
		}
		if tp.Change != "" {
			t.Errorf("no comparison, no change: %+v", tp)
		}
	}
}

func TestPartitionLoadsKeepsWhatCouldNotBeMeasuredAtMinusOne(t *testing.T) {
	topo := insTopo(map[string][][]int32{"a": {{1, 2}}})
	got := PartitionLoads(topo, LoadInputs{In: func(string, int32) (float64, bool) { return 4, true }, Mean: func(string) (int64, bool) { return 50, true }}, nil)
	if len(got) != 1 || got[0].MsgIn != 4 || got[0].BytesIn != 200 || got[0].Size != -1 || got[0].MsgOut != -1 || got[0].Lag != -1 {
		t.Fatalf("%+v", got)
	}
}
