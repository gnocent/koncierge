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
)

// A live tail lasts for minutes: the stop does not wait for it for the whole
// grace period, it ends it. A request that writes is another matter, and still
// has the grace period.
func TestServeShutdownEndsLiveTails(t *testing.T) {
	grace := shutdownGrace
	shutdownGrace = 8 * time.Second
	t.Cleanup(func() { shutdownGrace = grace })
	addr := freeAddr(t)
	cfg, err := config.Parse([]byte("server:\n  listen: " + addr + "\n  data_dir: " + filepath.ToSlash(t.TempDir()) +
		"\nclusters:\n  - id: demo\n    sim: small\n    messages: {readers: true}\n"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- serve(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "", nil) }()

	// The tail opens once the first reading has listed the topics.
	var resp *http.Response
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		r, err := http.Get("http://" + addr + "/api/v1/clusters/demo/topics/clickstream/tail")
		if err == nil && r.StatusCode == http.StatusOK {
			resp = r
			break
		}
		if err == nil {
			r.Body.Close()
		}
		if time.Now().After(deadline) {
			t.Fatalf("the tail never opened: %v", err)
		}
	}
	defer resp.Body.Close()

	start := time.Now()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("serve: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("serve did not stop")
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("the stop took %s with a live tail open: it waited for it", took.Round(time.Millisecond))
	}
}
