package diag

import (
	"slices"
	"testing"

	"koncierge/internal/source"
)

func nowTopo() *source.Topology {
	return &source.Topology{Topics: []source.Topic{
		{Name: "a", MinISR: 2, Partitions: []source.Partition{
			{ID: 0, Leader: 1, Replicas: []int32{1, 5, 7}, ISR: []int32{1, 7}},
			{ID: 1, Leader: 1, Replicas: []int32{1, 5, 9}, ISR: []int32{1}},
			{ID: 2, Leader: 1, Replicas: []int32{1, 2, 3}, ISR: []int32{1, 2, 3}},
		}},
		{Name: "b", Partitions: []source.Partition{ // minimum not read: the usual 2
			{ID: 0, Leader: 4, Replicas: []int32{4, 5}, ISR: []int32{4}},
			{ID: 1, Leader: 4, Replicas: []int32{4}, ISR: []int32{4}},
		}},
	}}
}

func ref(t string, p int32) source.PartitionRef { return source.PartitionRef{Topic: t, Partition: p} }

// Each partition is read in the order given: back above its minimum, still under, gone, minimum not read.
func TestPartitionsNowReadsEachInOrder(t *testing.T) {
	got, common := PartitionsNow(nowTopo(), []source.PartitionRef{ref("a", 1), ref("a", 0), ref("a", 2), ref("gone", 0), ref("b", 0), ref("b", 1)})
	want := []struct{ known, under bool }{{true, true}, {true, false}, {true, false}, {false, false}, {true, true}, {true, false}}
	for i, w := range want {
		if got[i].Known != w.known || got[i].Under != w.under {
			t.Errorf("%d: %+v", i, got[i])
		}
	}
	if got[0].Min != 2 || got[4].Min != 2 || got[5].Min != 1 {
		t.Errorf("minimums %d %d %d", got[0].Min, got[4].Min, got[5].Min)
	}
	if got[0].Ref != ref("a", 1) {
		t.Errorf("ref %+v", got[0].Ref)
	}
	// a/1 is out of the ISR for 5 and 9, b/0 for 5: they have the broker 5 in common.
	if !slices.Equal(common, []int32{5}) {
		t.Errorf("common %v", common)
	}
}

// Nothing under its minimum: no common point; one alone: all its brokers out of the ISR.
func TestPartitionsNowCommonPoint(t *testing.T) {
	if _, common := PartitionsNow(nowTopo(), []source.PartitionRef{ref("a", 0), ref("a", 2)}); common != nil {
		t.Errorf("nobody under: %v", common)
	}
	if _, common := PartitionsNow(nowTopo(), []source.PartitionRef{ref("a", 1)}); !slices.Equal(common, []int32{5, 9}) {
		t.Errorf("one: %v", common)
	}
	if out, common := PartitionsNow(nil, []source.PartitionRef{ref("a", 1)}); len(out) != 1 || out[0].Known || common != nil {
		t.Errorf("no capture: %+v %v", out, common)
	}
}
