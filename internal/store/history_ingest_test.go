package store

import (
	"testing"
	"time"
)

func brokerConfigEvents(evs []Event) int {
	n := 0
	for _, ev := range evs {
		if ev.Type == EvBrokerConfigChanged {
			n++
		}
	}
	return n
}

// A key that the source begins to keep (the listeners, in the v31) is read for the first time at every broker: that is no change of
// their configuration.
func TestAKeptKeyThatAppearsIsNoChange(t *testing.T) {
	e := newHEnv(t)
	first := baseTopo(hist0.UnixMilli())
	e.ingest(first, CaptureOK)
	second := next(first, 30*time.Second)
	for i := range second.Brokers {
		second.Brokers[i].Config = map[string]string{"log.dirs": "/data", "advertised.listeners": "PLAINTEXT://kafka-a:9092"}
	}
	_, evs := e.ingestWith(second, nil)
	if n := brokerConfigEvents(evs); n != 0 {
		t.Fatalf("%d broker_config_changed for keys that only appeared", n)
	}
}

// A listener that is announced differently is a change, and says only that key; the keys that appeared with it are not named.
func TestAChangedListenerIsAChange(t *testing.T) {
	e := newHEnv(t)
	first := baseTopo(hist0.UnixMilli())
	first.Brokers[0].Config = map[string]string{"log.dirs": "/data", "advertised.listeners": "PLAINTEXT://kafka-a:9092"}
	e.ingest(first, CaptureOK)
	second := next(first, 30*time.Second)
	second.Brokers[0].Config = map[string]string{"log.dirs": "/data", "advertised.listeners": "PLAINTEXT://10.0.0.1:9092", "inter.broker.listener.name": "PLAINTEXT"}
	_, evs := e.ingestWith(second, nil)
	if n := brokerConfigEvents(evs); n != 1 {
		t.Fatalf("%d broker_config_changed, want 1", n)
	}
	for _, ev := range evs {
		if ev.Type == EvBrokerConfigChanged && (ev.Subject != "1" || len(ev.Details) == 0) {
			t.Errorf("event %+v", ev)
		}
	}
}
