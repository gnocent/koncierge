package store

import (
	"context"
	"testing"
)

// The failed partitions of a job are grouped by error, the most frequent first, and the
// page of the job can keep one error.
func TestTheFailuresOfAJobAreGroupedByErrorAndFiltered(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	var items []MoveItem
	for p := int32(0); p < 5; p++ {
		items = append(items, MoveItem{Topic: "a", Partition: p, Before: []int32{1}, After: []int32{2}})
	}
	id, err := st.CreateMoveJob(ctx, MoveJob{Cluster: "c", Kind: "placement.move", Target: "a", Actor: "alice", Rate: 1}, items)
	if err != nil {
		t.Fatal(err)
	}
	e1 := "kafka:INVALID_REPLICA_ASSIGNMENT: not the same factor"
	e2 := "topic_gone"
	failed := []MoveItem{
		{Topic: "a", Partition: 0, Error: e2},
		{Topic: "a", Partition: 1, Error: e1},
		{Topic: "a", Partition: 2, Error: e1},
	}
	if err := st.SetMoveItems(ctx, id, failed, ItemFailed); err != nil {
		t.Fatal(err)
	}
	got, err := st.MoveFailures(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != (MoveFailure{e1, 2}) || got[1] != (MoveFailure{e2, 1}) {
		t.Fatalf("failures: %v", got)
	}
	kept, err := st.MoveItemsFailing(ctx, id, ItemFailed, e1, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(kept) != 2 || kept[0].Partition != 1 || kept[1].Partition != 2 {
		t.Errorf("kept: %v", kept)
	}
	if none, _ := st.MoveFailures(ctx, id+1); len(none) != 0 {
		t.Errorf("another job: %v", none)
	}
}
