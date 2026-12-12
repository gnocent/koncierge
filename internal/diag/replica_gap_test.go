package diag

import (
	"testing"

	"koncierge/internal/source"
)

func gapTopo() *source.Topology {
	// orders/0 led by 1, replica 2 out of the ISR; orders/1 led by 1, replica 2 in the ISR; orders/2 led by 3, replica 2 out; no leader on 3.
	return &source.Topology{Topics: []source.Topic{{Name: "orders", Partitions: []source.Partition{
		{ID: 0, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1}},
		{ID: 1, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1, 2}},
		{ID: 2, Leader: 3, Replicas: []int32{3, 2}, ISR: []int32{3}},
		{ID: 3, Leader: -1, Replicas: []int32{3, 2}, ISR: nil},
		{ID: 4, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1}, Adding: []int32{2}},
	}}}}
}

func gapSizes(m map[[2]int32]int64) []source.ReplicaSize {
	var out []source.ReplicaSize
	for k, v := range m {
		out = append(out, source.ReplicaSize{Topic: "orders", Partition: k[0], Broker: k[1], Size: v})
	}
	return out
}

func TestReplicaGapsClosingStallingAndMeasuring(t *testing.T) {
	before := gapSizes(map[[2]int32]int64{{0, 1}: 1000, {0, 2}: 400, {2, 3}: 1000, {2, 2}: 600})
	now := gapSizes(map[[2]int32]int64{{0, 1}: 1100, {0, 2}: 800, {2, 3}: 1100, {2, 2}: 600})
	got := ReplicaGaps(gapTopo(), now, before, 100_000, 40_000, 2)
	if len(got) != 2 {
		t.Fatalf("%+v", got) // partitions 0 and 2; 1 is in the ISR, 3 has no leader to compare with, 4 is a reassignment
	}
	by := map[int32]ReplicaGap{}
	for _, g := range got {
		by[g.Partition] = g
	}
	// Partition 0: the gap went from 600 to 300 in 60 s, 5 B/s: 60 s to go.
	if g := by[0]; g.State != GapCatching || g.Gap != 300 || *g.GapBefore != 600 || g.Rate != 5 || *g.ETASeconds != 60 {
		t.Errorf("closing: %+v", g)
	}
	// Partition 2: the gap grew from 400 to 500.
	if g := by[2]; g.State != GapStalled || g.Gap != 500 || g.ETASeconds != nil {
		t.Errorf("stalled: %+v", g)
	}
	if got[0].Partition != 2 {
		t.Errorf("not sorted by the greatest gap: %+v", got)
	}
}

func TestReplicaGapsWithoutAnEarlierReadingOrWithoutSizes(t *testing.T) {
	now := gapSizes(map[[2]int32]int64{{0, 1}: 1100, {0, 2}: 800})
	g := ReplicaGaps(gapTopo(), now, nil, 100_000, 0, 2)
	var p0 ReplicaGap
	for _, x := range g {
		if x.Partition == 0 {
			p0 = x
		}
	}
	if p0.State != GapMeasuring || p0.Gap != 300 || p0.GapBefore != nil {
		t.Errorf("first reading: %+v", p0)
	}
	for _, x := range ReplicaGaps(gapTopo(), nil, nil, 0, 0, 2) {
		if x.State != GapUnknown || x.Gap != 0 {
			t.Errorf("sizes not read: %+v", x)
		}
	}
}

// A gap that closed since the earlier reading is a replica that caught up, not one that stands still.
func TestReplicaGapClosedIsCatching(t *testing.T) {
	before := gapSizes(map[[2]int32]int64{{0, 1}: 1000, {0, 2}: 400})
	now := gapSizes(map[[2]int32]int64{{0, 1}: 1100, {0, 2}: 1100})
	for _, g := range ReplicaGaps(gapTopo(), now, before, 100_000, 40_000, 2) {
		if g.Partition == 0 && (g.State != GapCatching || g.Gap != 0) {
			t.Errorf("closed gap: %+v", g)
		}
	}
}
