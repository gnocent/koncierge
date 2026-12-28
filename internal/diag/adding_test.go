package diag

import (
	"slices"
	"testing"

	"koncierge/internal/model"
	"koncierge/internal/source"
)

// A replica being added is not a missing copy, wherever copies are counted.
func TestAddingIsNotAMissingCopy(t *testing.T) {
	tp := source.Topic{Name: "a", MinISR: 2, Partitions: []source.Partition{
		{ID: 0, Leader: 1, Replicas: []int32{4, 1, 2}, ISR: []int32{1, 2}, Adding: []int32{4}},
		{ID: 1, Leader: 1, Replicas: []int32{4, 1, 2}, ISR: []int32{1}, Adding: []int32{4}},
	}}
	topo := &source.Topology{Topics: []source.Topic{tp}}
	if got := BuildFamilies(Input{Topology: topo}, &model.Families{})[0].UnderReplicated; got != 1 {
		t.Errorf("families: %d under replicated, want 1", got)
	}
	if got := RealImpact(topo, topo, 1).UnderReplicated; got != 1 {
		t.Errorf("impact: %d under replicated, want 1", got)
	}
	links := ReplicaLinks([]*source.Topic{&tp}, func(string) (float64, bool) { return 0, true }, nil)
	out := 0
	for _, l := range links.Brokers {
		out += l.OutOfSync
	}
	if out != 1 {
		t.Errorf("links: %d copies out of sync, want 1", out)
	}
	_, common := PartitionsNow(topo, []source.PartitionRef{{Topic: "a", Partition: 1}})
	if !slices.Equal(common, []int32{2}) {
		t.Errorf("common brokers: %v, want [2]", common)
	}
}
