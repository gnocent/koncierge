package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"koncierge/internal/store"
)

// A draft is kept 30 days after its last change, a sent message as long as the journal (a year).
func TestJanitorPurgesMessages(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc, st, clk := newTestService(t, authConfig(ModeLocal))
	oldDraft, _ := st.AddMessageDraft(ctx, store.MessageDraft{Author: "alice", Lang: "en"})
	oldSent, _ := st.BeginMessageSent(ctx, store.MessageSent{Author: "alice", Subject: "old", Text: "t", Pieces: "[]", Channels: "[]", Recipients: "[]", Clusters: "[]"})
	clk.Advance(364 * 24 * time.Hour)
	youngDraft, _ := st.AddMessageDraft(ctx, store.MessageDraft{Author: "alice", Lang: "en"})
	youngSent, _ := st.BeginMessageSent(ctx, store.MessageSent{Author: "alice", Subject: "young", Text: "t", Pieces: "[]", Channels: "[]", Recipients: "[]", Clusters: "[]"})
	done := make(chan struct{})
	go func() { svc.Janitor(ctx); close(done) }()
	clk.BlockUntil(1)
	clk.Advance(2 * 24 * time.Hour) // the old draft is 366 days old, the young one 2
	clk.BlockUntil(1)               // the second wait: the first purge is done
	if _, err := st.MessageDraft(ctx, oldDraft.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("old draft kept: %v", err)
	}
	if _, err := st.MessageDraft(ctx, youngDraft.ID); err != nil {
		t.Errorf("young draft purged: %v", err)
	}
	if _, err := st.MessageSent(ctx, oldSent.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("old line kept: %v", err)
	}
	if _, err := st.MessageSent(ctx, youngSent.ID); err != nil {
		t.Errorf("young line purged: %v", err)
	}
	cancel()
	<-done
}
