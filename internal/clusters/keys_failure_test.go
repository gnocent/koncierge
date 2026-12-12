package clusters

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	"koncierge/internal/source"
)

// refusedSource refuses to read every partition.
type refusedSource struct{ source.Source }

func (s *refusedSource) Scan(context.Context, string, int32, int64, func(source.Record) bool) error {
	return errors.New("read refused on the topic")
}

// blockedSource holds the listing of the offsets until its context ends, and says that it was reached.
type blockedSource struct {
	source.Source
	once    sync.Once
	reached chan struct{}
}

func (s *blockedSource) OffsetAfter(ctx context.Context, topic string, p int32, ms int64) (int64, error) {
	s.once.Do(func() { close(s.reached) })
	<-ctx.Done()
	return 0, ctx.Err()
}

func keysMemoed(m *maskRig) int {
	m.c.analyses.mu.Lock()
	defer m.c.analyses.mu.Unlock()
	return len(m.c.analyses.keys)
}

// Every partition refused and nothing read: the cause is told as an error, and no analysis is kept for MCP.
func TestKeysRouteAllRefusedGives502AndKeepsNothing(t *testing.T) {
	m := keysRouteRig(t)
	m.produce("hot-events", "client-0", []byte(`{"id":1}`))
	m.c.src = &refusedSource{Source: m.c.src}
	status, _, body := m.keys(m.alice, "hot-events", "")
	if status != http.StatusBadGateway || !strings.Contains(body, "read refused") || keysMemoed(m) != 0 {
		t.Fatalf("%d, kept %d: %s", status, keysMemoed(m), body)
	}
}

// Stopped before the listing of the offsets ends: told as stopped, with nothing kept.
func TestKeysRouteStoppedBeforeItBeganKeepsNothing(t *testing.T) {
	m := keysRouteRig(t)
	m.produce("hot-events", "client-0", []byte(`{"id":1}`))
	blocked := &blockedSource{Source: m.c.src, reached: make(chan struct{})}
	m.c.src = blocked
	type answer struct {
		status int
		out    keysOut
		body   string
	}
	done := make(chan answer, 1)
	go func() {
		status, out, body := m.keys(m.alice, "hot-events", "?id=stop-me")
		done <- answer{status, out, body}
	}()
	<-blocked.reached
	for m.delAs(m.alice, "/api/v1/clusters/demo/topics/hot-events/messages/running/stop-me") != http.StatusNoContent {
	}
	if a := <-done; a.status != 200 || !a.out.Stopped || keysMemoed(m) != 0 {
		t.Fatalf("%d, kept %d: %s", a.status, keysMemoed(m), a.body)
	}
}
