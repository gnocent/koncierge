package store

import (
	"context"
	"testing"
	"time"
)

// With no line kept by the cap, ReplaceCapped reads only: it does not wait for a writer.
func TestReplaceCappedLeavesAtOnceWhenNothingIsKept(t *testing.T) {
	st := digestStore(t)
	put(t, st, "w", "c", "a", "start", 0, 1)
	tx, err := st.Meta.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO alert_outbox(channel, payload, next_at) VALUES ('w', '{}', 1)`); err != nil { // holds the write lock
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := st.ReplaceCapped(ctx, 5); err != nil {
		t.Fatalf("it waited for the writer: %v", err)
	}
}
