package diag

import "testing"

func nv(v ...float64) []*float64 {
	out := make([]*float64, len(v))
	for i := range v {
		if v[i] >= 0 {
			out[i] = &v[i]
		}
	}
	return out
}

func TestABrokerAgainstItsNeighboursColumnByColumn(t *testing.T) {
	const k = 1 << 20
	times := []int64{1000, 2000, 3000}
	got := NeighboursOf(1, []NeighbourBroker{
		{ID: 1, Rack: "a", Counted: true, Values: nv(k, 9*k, 8*k)},
		{ID: 2, Rack: "a", Counted: true, Values: nv(k, 2*k, k), Estimated: true},
		{ID: 3, Rack: "a", Counted: true, Values: nv(3*k, k, -1)},
		{ID: 4, Rack: "b", Counted: true, Values: nv(k, k, k)},
		{ID: 5, Rack: "b", Values: nv(5*k, 5*k, 5*k)}, // not counted: in the sum only
	}, times, 10<<10)
	if got.Scope != ScopeRack || !got.Estimated || got.UnevenSince != 2000 || got.UnevenBefore {
		t.Fatalf("%+v", got)
	}
	c := got.Columns[1]
	if *c.Own != 9*k || c.Rack == nil || *c.Rack != (NeighbourBand{Min: k, Median: 2 * k, Max: 2 * k}) || *c.ClusterMedian != 1.5*k || *c.ClusterSum != 18*k {
		t.Errorf("%+v %+v", c, c.Rack)
	}
	// Two values in the rack: no band; three in the cluster: a median.
	if c := got.Columns[2]; c.Rack != nil || c.ClusterMedian == nil || *c.ClusterMedian != k {
		t.Errorf("%+v", c)
	}
}

func TestARackTooSmallIsReadAgainstTheCluster(t *testing.T) {
	const k = 1 << 20
	in := []NeighbourBroker{
		{ID: 1, Rack: "a", Counted: true, Values: nv(9*k, 9*k)},
		{ID: 2, Rack: "a", Counted: true, Values: nv(k, k)},
		{ID: 3, Rack: "b", Counted: true, Values: nv(k, k)},
	}
	got := NeighboursOf(1, in, []int64{1000, 2000}, 10<<10)
	if got.Scope != ScopeCluster || got.Columns[0].Rack == nil || got.Columns[0].Rack.Max != k || got.UnevenSince != 1000 || !got.UnevenBefore {
		t.Errorf("%+v", got)
	}
	got = NeighboursOf(1, in[:2], []int64{1000, 2000}, 10<<10)
	if c := got.Columns[0]; c.Rack != nil || c.ClusterMedian != nil || c.Own == nil || got.UnevenSince != 0 || got.UnevenBefore {
		t.Errorf("two brokers: %+v", got)
	}
}

// A column without a value says nothing: the gap is dated over it, and is still said when the last one is empty.
func TestAColumnWithoutAValueDoesNotEndTheGap(t *testing.T) {
	const k = 1 << 20
	in := []NeighbourBroker{
		{ID: 1, Counted: true, Values: nv(-1, 9*k, -1, 9*k, -1)},
		{ID: 2, Counted: true, Values: nv(-1, k, k, k, k)},
		{ID: 3, Counted: true, Values: nv(-1, k, k, k, k)},
		{ID: 4, Counted: true, Values: nv(-1, k, k, k, k)},
	}
	got := NeighboursOf(1, in, []int64{1000, 2000, 3000, 4000, 5000}, 10<<10)
	if got.UnevenSince != 2000 || !got.UnevenBefore {
		t.Errorf("since %d, before %v", got.UnevenSince, got.UnevenBefore)
	}
}

func TestTheSumSaysHowManyBrokersItLacks(t *testing.T) {
	const k = 1 << 20
	got := NeighboursOf(1, []NeighbourBroker{
		{ID: 1, Counted: true, Values: nv(k, k)},
		{ID: 2, Counted: true, Values: nv(k, -1)},
		{ID: 3, Values: nv(k, -1), Away: []bool{false, true}},
	}, []int64{1000, 2000}, 10<<10)
	if a, b := got.Columns[0].ClusterMissing, got.Columns[1].ClusterMissing; a != 0 || b != 1 {
		t.Errorf("missing %d then %d", a, b)
	}
}

// Two brokers that count in the rack of an empty one make no band: the cluster is read.
func TestARackWithTwoCountedBrokersIsNotTheScopeOfAnEmptyOne(t *testing.T) {
	const k = 1 << 20
	in := []NeighbourBroker{{ID: 1, Rack: "a", Values: nv(0)}}
	for id := range int32(5) {
		rack := "a"
		if id > 1 {
			rack = "b"
		}
		in = append(in, NeighbourBroker{ID: id + 2, Rack: rack, Counted: true, Values: nv(k)})
	}
	if got := NeighboursOf(1, in, []int64{1000}, 10<<10); got.Scope != ScopeCluster || got.Columns[0].Rack == nil {
		t.Errorf("%s %+v", got.Scope, got.Columns[0])
	}
}
