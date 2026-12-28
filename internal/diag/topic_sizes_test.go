package diag

import (
	"testing"

	"koncierge/internal/source"
)

func sizesTopology() *source.Topology {
	rep := func(topic string, p, b int32, size int64) source.ReplicaSize {
		return source.ReplicaSize{Topic: topic, Partition: p, Broker: b, Size: size}
	}
	return &source.Topology{
		Topics: []source.Topic{
			{Name: "whole", Partitions: []source.Partition{{ID: 0, Replicas: []int32{1, 2}}}},
			{Name: "empty", Partitions: []source.Partition{{ID: 0, Replicas: []int32{1, 2}}}},
			{Name: "kept", Partitions: []source.Partition{{ID: 0, Replicas: []int32{1, 3}}}},
			{Name: "never", Partitions: []source.Partition{{ID: 0, Replicas: []int32{1, 4}}}},
			{Name: "gap", Partitions: []source.Partition{{ID: 0, Replicas: []int32{1, 2}}}},
		},
		ReplicaSizes: []source.ReplicaSize{rep("whole", 0, 1, 10), rep("whole", 0, 2, 10), rep("empty", 0, 1, 0), rep("empty", 0, 2, 0),
			rep("kept", 0, 1, 5), rep("kept", 0, 3, 5), rep("never", 0, 1, 7), rep("gap", 0, 1, 3), rep("gap", 0, 2, 3)},
		LogDirsKept: []int32{3},
		SizeGaps:    []string{"gap"},
	}
}

// One sum of the copies of a topic, with the state that every reader of a size says the same way: an empty topic is 0,
// a broker that was never read makes the size missing, one that was kept makes it kept.
func TestTopicSizes(t *testing.T) {
	topo := sizesTopology()
	got := TopicSizes(topo)
	want := map[string]Size{
		"whole": {20, 2, SizeWhole}, "empty": {0, 2, SizeWhole}, "kept": {10, 2, SizeKept},
		"never": {7, 1, SizeMissing}, "gap": {6, 2, SizeMissing},
	}
	for n, w := range want {
		if got[n] != w {
			t.Errorf("%s: %+v, want %+v", n, got[n], w)
		}
	}
	if again := TopicSizes(topo); len(again) != len(got) {
		t.Errorf("a second call differs")
	}
	if TopicSizes(&source.Topology{}) != nil {
		t.Errorf("no size read must be nil, not zeros")
	}
}
