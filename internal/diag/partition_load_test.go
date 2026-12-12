package diag

import (
	"testing"

	"koncierge/internal/source"
)

func TestSkewIsTheHighestOverTheMedian(t *testing.T) {
	if r, top, ok := Skew([]float64{1, 1, 1, 8}); !ok || r != 8 || top != 3 {
		t.Errorf("1 1 1 8: %v %d %v", r, top, ok)
	}
	if r, top, ok := Skew([]float64{2, 4, 6, 8}); !ok || r != 8.0/5 || top != 3 {
		t.Errorf("even count, median 5: %v %d %v", r, top, ok)
	}
	if _, _, ok := Skew([]float64{0, 0, 7}); ok {
		t.Errorf("a median of zero has no ratio")
	}
	if _, _, ok := Skew([]float64{5}); ok {
		t.Errorf("one value has no ratio")
	}
}

func TestFairShareRoundsUpAndIsAtLeastOne(t *testing.T) {
	for _, c := range []struct{ n, b, want int }{{3, 12, 1}, {13, 12, 2}, {24, 12, 2}, {0, 4, 1}, {5, 0, 5}} {
		if got := FairShare(c.n, c.b); got != c.want {
			t.Errorf("FairShare(%d, %d) = %d, want %d", c.n, c.b, got, c.want)
		}
	}
}

func TestPartitionLoadsLeavesWhatWasNotMeasuredAtMinusOne(t *testing.T) {
	topo := &source.Topology{Topics: []source.Topic{
		{Name: "a", Partitions: []source.Partition{{ID: 0, Leader: 1, Replicas: []int32{1, 2}}, {ID: 1, Leader: -1, Replicas: []int32{2, 1}}}},
		{Name: "b", Partitions: []source.Partition{{ID: 0, Leader: 2, Replicas: []int32{2}}}},
	}}
	in := LoadInputs{
		Sizes: map[source.PartitionRef]int64{{Topic: "a", Partition: 0}: 100},
		In:    func(topic string, p int32) (float64, bool) { return 10, topic == "a" && p == 0 },
		Out:   func(topic string, p int32) (float64, bool) { return 4, topic == "a" && p == 0 },
		Lag:   func(topic string, p int32) (int64, bool) { return 7, topic == "a" && p == 0 },
		Mean:  func(topic string) (int64, bool) { return 50, topic == "a" },
	}
	got := PartitionLoads(topo, in, nil)
	if len(got) != 3 {
		t.Fatalf("%d loads", len(got))
	}
	if g := got[0]; g.Size != 100 || g.MsgIn != 10 || g.BytesIn != 500 || g.MsgOut != 4 || g.Lag != 7 || g.Leader != 1 {
		t.Errorf("a/0: %+v", g)
	}
	if g := got[1]; g.Size != -1 || g.MsgIn != -1 || g.BytesIn != -1 || g.MsgOut != -1 || g.Lag != -1 || g.Leader != -1 {
		t.Errorf("a/1 is not measured: %+v", g)
	}
	if only := PartitionLoads(topo, in, func(n string) bool { return n == "b" }); len(only) != 1 || only[0].Topic != "b" {
		t.Errorf("keep: %+v", only)
	}
}
