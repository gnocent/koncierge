package diag

import (
	"testing"

	"koncierge/internal/source"
)

// A partition of three copies of 100 bytes weighs 300 for the topic and 100 for one copy; a copy on its way is in neither.
func TestPartitionCopySizesIsOneCopyNotTheThree(t *testing.T) {
	topo := &source.Topology{
		Topics: []source.Topic{{Name: "a", Partitions: []source.Partition{{ID: 0, Replicas: []int32{1, 2, 3}, Adding: []int32{3}}}}},
		ReplicaSizes: []source.ReplicaSize{
			{Topic: "a", Partition: 0, Broker: 1, Size: 100},
			{Topic: "a", Partition: 0, Broker: 2, Size: 90},
			{Topic: "a", Partition: 0, Broker: 3, Size: 400},
		},
	}
	if got := PartitionCopySizes(topo, "a")[0]; got != 100 {
		t.Errorf("one copy: %d, want 100", got)
	}
	if got := PartitionSizes(topo, "a")[0]; got != 190 {
		t.Errorf("the copies: %d, want 190", got)
	}
}

// A move that ended between two readings leaves the old copy beside the new one: three copies, not four.
func TestSizesIgnoreACopyThePartitionNoLongerHas(t *testing.T) {
	topo := &source.Topology{
		Topics: []source.Topic{{Name: "a", Partitions: []source.Partition{{ID: 0, Replicas: []int32{1, 2, 4}}}}},
		ReplicaSizes: []source.ReplicaSize{
			{Topic: "a", Partition: 0, Broker: 1, Size: 100},
			{Topic: "a", Partition: 0, Broker: 2, Size: 100},
			{Topic: "a", Partition: 0, Broker: 3, Size: 100}, // the old copy, gone from Replicas
			{Topic: "a", Partition: 0, Broker: 4, Size: 100},
			{Topic: "gone", Partition: 0, Broker: 9, Size: 7}, // a topic the topology does not list
		},
	}
	z := TopicSizes(topo)["a"]
	if z.Bytes != 300 || z.Copies != 3 || z.State != SizeWhole {
		t.Errorf("topic: %+v, want 300 bytes of 3 copies, whole", z)
	}
	if got := PartitionSizes(topo, "a")[0]; got != 300 {
		t.Errorf("partition: %d, want 300", got)
	}
	if got := AllPartitionSizes(topo)[source.PartitionRef{Topic: "a", Partition: 0}]; got != 300 {
		t.Errorf("export: %d, want 300", got)
	}
	if got := TopicSizes(topo)["gone"].Bytes; got != 7 {
		t.Errorf("unlisted topic: %d, want 7", got)
	}
}
