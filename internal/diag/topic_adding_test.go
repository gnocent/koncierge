package diag

import (
	"testing"

	"koncierge/internal/source"
)

// A copy on its way to a broker is in no size of a topic, nor in the sizes of its partitions.
func TestTopicSizesLeaveOutACopyOnItsWay(t *testing.T) {
	topo := &source.Topology{
		Topics: []source.Topic{{Name: "moving", Partitions: []source.Partition{{ID: 0, Replicas: []int32{1, 2, 3}, Adding: []int32{3}}}}},
		ReplicaSizes: []source.ReplicaSize{{Topic: "moving", Partition: 0, Broker: 1, Size: 10}, {Topic: "moving", Partition: 0, Broker: 2, Size: 10},
			{Topic: "moving", Partition: 0, Broker: 3, Size: 6}},
	}
	z := TopicSizes(topo)["moving"]
	if z.Bytes != 20 || z.Copies != 2 || z.State != SizeWhole {
		t.Errorf("size of the topic = %+v, want 20 over 2 copies, whole", z)
	}
	if got := PartitionSizes(topo, "moving")[0]; got != 20 {
		t.Errorf("size of the partition = %d, want 20", got)
	}
}
