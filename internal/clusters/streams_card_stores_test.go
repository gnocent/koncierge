package clusters

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/streams"
)

// The factor of the changelogs counted is the smallest and the largest that the topology of the pass knows; a factor
// not known is not counted (never 0 taken for a factor).
func TestStreamsCopiesOfTheChangelogs(t *testing.T) {
	app := &streams.Application{Stores: []streams.Store{{Changelog: "a"}, {Changelog: "b"}, {Changelog: "c"}, {Changelog: "d"}}}
	facts := streamsFacts{Topics: map[string]streams.TopicFacts{"a": {Replicas: 3}, "b": {Replicas: 2}, "c": {Replicas: 0}}}
	if lo, hi := streamsCopiesOf(app, facts); lo != 2 || hi != 3 {
		t.Fatalf("copies: %d to %d, wanted 2 to 3", lo, hi)
	}
	if lo, hi := streamsCopiesOf(app, streamsFacts{}); lo != 0 || hi != 0 {
		t.Fatalf("nothing known: %d to %d", lo, hi)
	}
}

// The card carries the sizes of the stores from the pass, at most 12, null for a size missing, null without a pass.
func TestStreamsCardStoresComeFromThePass(t *testing.T) {
	r := streamsRig(t)
	var st streams.State
	for i := 0; i < 15; i++ {
		st.Stores = append(st.Stores, streams.StoreState{Name: "s", Bytes: int64(10 + i), Complete: i != 1})
	}
	st.CopiesMin, st.CopiesMax = 2, 3
	lags := []streamsSubLag{{Known: true, NowKnown: true}, {Known: true, NowKnown: true, Rising: true}}
	r.c.streamsMemo.compute = func(*Cluster, context.Context, time.Time) *streamsReport {
		return &streamsReport{At: 1, Apps: map[string]*streamsAppReport{"orders-enricher": {State: &st, Lags: lags}}}
	}
	if !r.c.streamsPass(r.ctx) {
		t.Fatal("pass")
	}
	var l struct {
		Items []struct {
			Name   string            `json:"name"`
			Stores []streamCardStore `json:"store_sizes"`
			Rising *bool             `json:"lag_rising"`
		} `json:"items"`
	}
	r.get("/api/v1/clusters/demo/streams", &l)
	found := false
	for _, it := range l.Items {
		if it.Name != "orders-enricher" {
			continue
		}
		found = true
		if it.Rising == nil || !*it.Rising {
			t.Fatalf("lag rising: %v", it.Rising)
		}
		if len(it.Stores) != 12 || it.Stores[1].Bytes != nil || it.Stores[0].Bytes == nil || *it.Stores[0].Bytes != 10 {
			t.Fatalf("stores of the card: %+v", it.Stores)
		}
	}
	if !found {
		t.Fatal("no card")
	}
	var o struct {
		State *streamStateView `json:"kept_state"`
	}
	r.get("/api/v1/clusters/demo/streams/orders-enricher", &o)
	if o.State == nil || o.State.CopiesMin != 2 || o.State.CopiesMax != 3 {
		t.Fatalf("copies: %+v", o.State)
	}
}
