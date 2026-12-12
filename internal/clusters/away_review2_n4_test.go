package clusters

import (
	"testing"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// F3a review 2, N4: a reordering done whose capture is older than the end of the job counts as laid (the capture still shows the old
// order): the demotion is open and holds what the away broker still leads. A capture after the end shows the order for what it is.
func TestJudgeDemotionALateCaptureCountsALaidReorderingAsLaid(t *testing.T) {
	ref := source.PartitionRef{Topic: "t", Partition: 0}
	now := map[source.PartitionRef]source.Partition{ref: {ID: 0, Replicas: []int32{1, 2, 3}, Leader: 1}}
	items := []store.MoveItem{{Topic: "t", Partition: 0, Before: []int32{1, 2, 3}, After: []int32{2, 1, 3}, State: store.ItemDone}}
	parts, held, open := judgeDemotion(false, 200, 100, []int32{1}, items, now, map[source.PartitionRef]bool{}, map[source.PartitionRef]bool{})
	if !open || held != 1 || !parts[ref] {
		t.Errorf("late capture: open %v, held %d, parts %v", open, held, parts)
	}
	if _, _, open = judgeDemotion(false, 200, 300, []int32{1}, items, now, map[source.PartitionRef]bool{}, map[source.PartitionRef]bool{}); open {
		t.Error("a capture after the end of the job that does not show the order laid keeps the demotion open")
	}
}
