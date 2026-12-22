package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/store"
)

// RequestRestart stops serve like a signal does, and marks the restart as asked.
func TestServeRestartRequestStopsCleanly(t *testing.T) {
	addr := freeAddr(t)
	cfg, err := config.Parse([]byte("server:\n  listen: " + addr + "\n  data_dir: " + filepath.ToSlash(t.TempDir()) + "\nclusters:\n  - {id: s, sim: small}\n"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, rs := withRestart(context.Background())
	var srvStarted = make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- serveWith(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "", nil, func(context.Context, *store.Store) { close(srvStarted) })
	}()
	select {
	case <-srvStarted:
	case <-time.After(20 * time.Second):
		t.Fatal("serve did not start")
	}
	if rs.asked.Load() {
		t.Fatal("restart asked before any request")
	}
	// The restart is requested through the function the server holds.
	rs.request()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("serve: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("serve did not stop")
	}
	if !rs.asked.Load() {
		t.Error("restart not marked as asked")
	}
	if _, err := http.Get("http://" + addr + "/healthz"); err == nil {
		t.Error("the port is still open")
	}
}
