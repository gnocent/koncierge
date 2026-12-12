package store

import (
	"context"
	"testing"
)

// The lines that a channel keeps are counted for the clusters asked for only, as the failures of the page are.
func TestCappedInCountsTheClustersAskedFor(t *testing.T) {
	ctx := context.Background()
	st := digestStore(t)
	put(t, st, "webhook", "c1", "a", "start", 1, 5000)
	put(t, st, "webhook", "c2", "b", "start", 1, 4000)
	if n, until, err := st.CappedIn(ctx, "webhook", []string{"c1"}); err != nil || n != 1 || until != 5000 {
		t.Fatalf("c1: %d %d %v", n, until, err)
	}
	if n, _, _ := st.CappedIn(ctx, "webhook", []string{"c3"}); n != 0 {
		t.Fatalf("c3: %d", n)
	}
	if n, until, _ := st.CappedIn(ctx, "webhook", nil); n != 2 || until != 4000 {
		t.Fatalf("all: %d %d", n, until)
	}
}
