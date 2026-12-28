package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/source"
)

func TestTopicSummaryAddingIsNotAMissingCopy(t *testing.T) {
	tp := &source.Topic{Name: "a", Partitions: []source.Partition{
		{ID: 0, Leader: 1, Replicas: []int32{4, 1, 2}, ISR: []int32{1, 2}, Adding: []int32{4}},
		{ID: 1, Leader: 1, Replicas: []int32{4, 1, 2}, ISR: []int32{1}, Adding: []int32{4}},
	}}
	if got := summarizeTopic(tp, nil, false).UnderReplicated; got != 1 {
		t.Errorf("summary: %d under replicated, want 1", got)
	}
}

func TestInternalTopicAddingIsNotAMissingCopy(t *testing.T) {
	tp := &source.Topic{Name: "a", Config: map[string]string{"cleanup.policy": "compact"}, Partitions: []source.Partition{
		{ID: 0, Leader: 1, Replicas: []int32{4, 1, 2}, ISR: []int32{1, 2}, Adding: []int32{4}},
		{ID: 1, Leader: 1, Replicas: []int32{4, 1, 2}, ISR: []int32{1}, Adding: []int32{4}},
	}[:1]}
	d := internalDefects(tp, "offsets", 3)
	if slices.ContainsFunc(d, func(x internalDefect) bool { return x.Code == "under_replicated" }) {
		t.Errorf("defects: %+v, want no under_replicated", d)
	}
}
