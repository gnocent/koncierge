package store

import (
	"context"
	"testing"
)

// F3a review 2, N15: an election that failed counts in the job (failed), shows on its page and in its failures, with the same total
// in the three; the elections that did not fail stay out of the counts, as before.
func TestAFailedElectionIsCountedAndShown(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	items := []MoveItem{
		{Topic: "a", Partition: 0, Before: []int32{1, 2}, After: []int32{1, 2}},
		{Topic: "a", Partition: 1, Before: []int32{1, 2}, After: []int32{1, 2}},
		{Topic: "a", Partition: 2, Before: []int32{1, 2}, After: []int32{2, 1}},
	}
	id, err := st.CreateMoveJob(ctx, MoveJob{Cluster: "c", Kind: "placement.leaders", Target: "a", Actor: "alice", Rate: 1}, items)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetMoveItems(ctx, id, []MoveItem{{Topic: "a", Partition: 0, Error: "kafka:PREFERRED_LEADER_NOT_AVAILABLE"}}, ItemFailed); err != nil {
		t.Fatal(err)
	}
	if err := st.SetMoveItems(ctx, id, []MoveItem{{Topic: "a", Partition: 1}}, ItemDone); err != nil {
		t.Fatal(err)
	}
	j, err := st.MoveJobByID(ctx, "c", id)
	if err != nil {
		t.Fatal(err)
	}
	fails, _ := st.MoveFailures(ctx, id)
	page, _ := st.MoveItemsFailing(ctx, id, ItemFailed, "", 10, 0)
	if j.Counts[ItemFailed] != 1 || len(fails) != 1 || fails[0].N != 1 || len(page) != 1 {
		t.Errorf("counts %v, failures %v, page %v: the failed election is not told alike", j.Counts, fails, page)
	}
	// F3a review 3, 12: the elections are counted apart, done and failed, so that a share can be told.
	if j.Elections[ItemFailed] != 1 || j.Elections[ItemDone] != 1 || j.Elections[ItemPending] != 0 || len(j.Elections) != 2 {
		t.Errorf("elections apart: %v", j.Elections)
	}
	if j.Counts[ItemDone] != 0 || j.Counts[ItemPending] != 1 {
		t.Errorf("the elections that did not fail are counted: %v", j.Counts)
	}
}
