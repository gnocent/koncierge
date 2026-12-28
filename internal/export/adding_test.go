package export

import (
	"testing"

	"koncierge/internal/source"
)

func TestBuildAddingIsNotAMissingCopy(t *testing.T) {
	in := fixture()
	in.Snapshot.Topology = &source.Topology{Topics: []source.Topic{{Name: "a", Partitions: []source.Partition{
		{ID: 0, Leader: 1, Replicas: []int32{4, 1, 2}, ISR: []int32{1, 2}, Adding: []int32{4}},
		{ID: 1, Leader: 1, Replicas: []int32{4, 1, 2}, ISR: []int32{1}, Adding: []int32{4}},
	}}}}
	_, topics, _ := walkTopics(in, &Frame{})
	if len(topics) != 1 || topics[0].UnderReplicated != 1 {
		t.Errorf("topics: %+v, want one with 1 under replicated", topics)
	}
}
