package main

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

// A send stopped between the journal and the relay is unknown when the server listens, by the real start (serveWith), not by a call of the test.
func TestServeTurnsTheSendsStillSendingUnknownBeforeItListens(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(ctx, dir, clock.Real{})
	if err != nil {
		t.Fatal(err)
	}
	entry, err := st.AuditBegin(ctx, "alice", "message.send.started", "", map[string]any{"state": "started"})
	if err != nil {
		t.Fatal(err)
	}
	line, err := st.BeginMessageSent(ctx, store.MessageSent{Author: "alice", Subject: "s", Text: "t", Pieces: "[]", Channels: "[]", Recipients: "[]", Clusters: "[]", Audit: entry})
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	cfg, err := config.Parse([]byte("server:\n  listen: " + freeAddr(t) + "\n  data_dir: " + filepath.ToSlash(dir) + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	seen := make(chan [2]string, 1)
	before := make(chan [2]string, 1)
	done := make(chan error, 1)
	look := func(c context.Context, s *store.Store) [2]string {
		l, _ := s.MessageSent(c, line.ID)
		act := ""
		all, _ := s.Audits(c, 100, 0)
		for _, a := range all {
			if a.ID == entry {
				act = a.Action
			}
		}
		return [2]string{l.State, act}
	}
	// A hook just before the port is taken: nothing can have been served yet, so this order is checked with no race.
	beforeListen = func(c context.Context, s *store.Store) { before <- look(c, s) }
	defer func() { beforeListen = nil }()
	go func() {
		done <- serveWith(sctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "", nil, func(c context.Context, s *store.Store) { seen <- look(c, s) })
	}()
	select {
	case got := <-before:
		if got != [2]string{"unknown", "alert.message"} {
			t.Errorf("before the port is taken: %v", got)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("never reached the listening")
	}
	select {
	case got := <-seen:
		if got != [2]string{"unknown", "alert.message"} {
			t.Errorf("at the first moment of listening: %v", got)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("never listened")
	}
	cancel()
	<-done
}

// A stop waits at least as long as a send to the relay may take.
func TestShutdownGraceCoversTheRelay(t *testing.T) {
	if shutdownGrace < alerts.RelayTimeout {
		t.Errorf("grace in use %s, relay %s", shutdownGrace, alerts.RelayTimeout)
	}
}
