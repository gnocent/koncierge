package store

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"koncierge/internal/source"
)

// The history keeps every ordinary setting away from its default: the first capture that does tells no change for them, a
// change of one is told afterwards, and nothing of a secret nor of a path is kept.
func TestNewKeptKeysAreNoChange(t *testing.T) {
	e := newHEnv(t)
	cur := baseTopo(hist0.UnixMilli())
	e.ingest(cur, CaptureOK)
	settings := func(threads string) []source.ConfigEntry {
		return []source.ConfigEntry{
			{Key: "num.replica.fetchers", Value: threads, Source: source.ConfigStaticBroker},
			{Key: "background.threads", Value: "10", Source: source.ConfigDefault},
			{Key: "ssl.keystore.password", Sensitive: true, Source: source.ConfigStaticBroker},
			{Key: "ssl.keystore.location", Value: "/witness-path.jks", Source: source.ConfigStaticBroker},
		}
	}
	first := next(cur, 30*time.Second)
	for i := range first.Brokers {
		first.Brokers[i].Settings = settings("4")
	}
	if _, evs := e.ingest(first, CaptureOK); len(evs) != 0 {
		t.Fatalf("keys newly kept: %+v", evs)
	}
	topo, _, err := e.h.StateAt(e.ctx, first.At)
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprint(topo.Broker(1).Config)
	if !strings.Contains(got, "num.replica.fetchers:4") || strings.Contains(got, "background") || strings.Contains(got, "ssl.") {
		t.Errorf("kept: %s", got)
	}
	later := next(first, 30*time.Second)
	for i := range later.Brokers {
		later.Brokers[i].Settings = settings("4")
	}
	later.Brokers[0].Settings = settings("8")
	if _, evs := e.ingest(later, CaptureOK); len(evs) != 1 || evs[0].Type != EvBrokerConfigChanged {
		t.Errorf("a change: %+v", evs)
	}
}
