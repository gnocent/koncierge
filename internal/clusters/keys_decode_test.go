package clusters

import (
	"context"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/registry"
	"koncierge/internal/registry/decode"
	"koncierge/internal/registry/fake"
	"koncierge/internal/source"
)

// holdSource gives one record, says so, and holds the reading until its context ends.
type holdSource struct {
	source.Source
	once    sync.Once
	emitted chan struct{}
}

func (s *holdSource) Scan(ctx context.Context, topic string, p int32, from int64, fn func(source.Record) bool) error {
	return s.Source.Scan(ctx, topic, p, from, func(r source.Record) bool {
		fn(r)
		s.once.Do(func() { close(s.emitted) })
		<-ctx.Done()
		return false
	})
}

// spentTransport counts the requests to the registry, and those that were asked with a context already ended.
type spentTransport struct {
	inner http.RoundTripper
	all   atomic.Int64
	spent atomic.Int64
}

func (t *spentTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	t.all.Add(1)
	if r.Context().Err() != nil {
		t.spent.Add(1)
	}
	return t.inner.RoundTrip(r)
}

// The keys shown are decoded after the reading, with a context that the stop of the reading did not end.
func TestKeysRouteDecodesTheKeysWithAContextOfTheirOwn(t *testing.T) {
	m := keysRouteRig(t)
	tr := &spentTransport{inner: m.reg.Transport()}
	client, err := registry.New(config.SchemaRegistry{URLs: []string{fake.SimURL}}, tr)
	if err != nil {
		t.Fatal(err)
	}
	m.c.decoder = decode.New(client, nil)
	m.produce("hot-events", string([]byte{0, 0, 0, 0, 1, 2, 3}), []byte(`{"id":1}`))
	hold := &holdSource{Source: m.c.src, emitted: make(chan struct{})}
	m.c.src = hold
	done := make(chan int, 1)
	go func() {
		status, _, _ := m.keys(m.alice, "hot-events", "?id=stop-me")
		done <- status
	}()
	<-hold.emitted
	for m.delAs(m.alice, "/api/v1/clusters/demo/topics/hot-events/messages/running/stop-me") != http.StatusNoContent {
	}
	if status := <-done; status != 200 {
		t.Fatalf("status %d", status)
	}
	if tr.all.Load() == 0 || tr.spent.Load() != 0 {
		t.Errorf("requests to the registry: %d, with a context already ended: %d", tr.all.Load(), tr.spent.Load())
	}
}
