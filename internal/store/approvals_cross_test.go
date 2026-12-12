package store

import (
	"context"
	"testing"
)

// A request that writes to another cluster (a replay onto it) counts for someone only when they operate
// that cluster too: it takes an operator of both to decide it.
func TestAReplayRequestCountsOnlyForAnOperatorOfBothClusters(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	add := func(request, author string) {
		t.Helper()
		if _, err := st.AddApproval(ctx, Approval{Cluster: "a", Kind: "topic.replay", Target: "t", Request: []byte(request), Author: author}); err != nil {
			t.Fatal(err)
		}
	}
	add(`{"kind":"topic.replay","topic":"t","target":"u"}`, "olga")
	add(`{"kind":"topic.replay","topic":"t","target":"u","target_cluster":"b"}`, "olga")
	add(`{"kind":"topic.replay","topic":"t","target":"u","target_cluster":"c"}`, "olga")
	add(`not json`, "olga")
	count := func(author string, operated ...string) int {
		t.Helper()
		n, err := st.PendingApprovals(ctx, "a", author, operated...)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	// The one on its own cluster (and the one that cannot be read, as such) count for every operator of a.
	if got := count("rita"); got != 2 {
		t.Errorf("an operator of a alone: %d", got)
	}
	if got := count("rita", "a", "b"); got != 3 {
		t.Errorf("an operator of a and b: %d", got)
	}
	if got := count("rita", "a", "b", "c"); got != 4 {
		t.Errorf("an operator of all: %d", got)
	}
	if got := count("olga", "a", "b", "c"); got != 0 {
		t.Errorf("the author: %d", got)
	}
}
