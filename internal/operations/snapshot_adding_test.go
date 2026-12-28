package operations

import (
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// A replica being added is not a missing copy, as in the measure of Kafka.
func TestTakeSnapshotAdding(t *testing.T) {
	tp := source.Topic{Name: "a", Partitions: []source.Partition{
		{ID: 0, Leader: 1, Replicas: []int32{4, 1, 2}, ISR: []int32{1, 2}, Adding: []int32{4}},
		{ID: 1, Leader: 1, Replicas: []int32{4, 1, 2}, ISR: []int32{1}, Adding: []int32{4}},
	}}
	s := TakeSnapshot(diag.Input{Topology: &source.Topology{Topics: []source.Topic{tp}}}, nil)
	if s.Cluster.UnderReplicated != 1 {
		t.Errorf("under replicated: %d, want 1", s.Cluster.UnderReplicated)
	}
}
