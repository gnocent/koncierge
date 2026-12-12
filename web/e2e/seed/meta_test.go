package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/sim"
	"koncierge/internal/store"
)

// metaEnd is a Thursday afternoon: the whole script stands in one week.
var metaEnd = time.Date(2026, 11, 12, 14, 32, 15, 0, time.UTC)

func readMeta(t *testing.T, data string, end time.Time) []store.Event {
	t.Helper()
	ctx := context.Background()
	ret := config.Retention{Fine: 3 * time.Hour, Coarse: 72 * time.Hour, Aggregates: 15 * 24 * time.Hour, Topology: 15 * 24 * time.Hour}
	h, err := store.OpenHistory(ctx, data, "meta", clock.NewManual(end), ret)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	evs, _, err := h.Events(ctx, 0, end.UnixMilli(), nil, 500, nil)
	if err != nil {
		t.Fatal(err)
	}
	return evs
}

// The journal of the cluster meta holds the events of the maquette and no other: the exact ones
// (ts_lo = ts_hi), the flap of the ISR, the gap and the bounded ones around it.
func TestTheJournalOfTheClusterMetaIsTheOneOfTheMaquette(t *testing.T) {
	data := t.TempDir()
	if err := seedMeta(context.Background(), data, "meta", metaEnd); err != nil {
		t.Fatal(err)
	}
	t0 := metaEnd.Add(-metaSpan).UnixMilli()
	step := metaStep.Milliseconds()
	type line struct {
		typ, subject string
		lo, hi       int64 // from the first capture, in ms; lo = hi: exact
		details      string
	}
	want := []line{ // oldest first
		{store.EvTopicCreated, "payments.orders.retry", retryCreated, retryCreated, ""},
		{store.EvMetadataLogGap, store.MetaLogSubject, gapFrom, gapTo, `"from_offset":41870`},
		{store.EvReassignFinished, "payments.orders/12", int64(metaGapAt) * step, int64(metaMovesDone) * step, `"replicas"`},
		{store.EvReplicasChanged, "payments.orders/12", int64(metaMovesDone-1) * step, int64(metaMovesDone) * step, `"from"`},
		{store.EvTopicCreated, sim.MetaLongTopic, int64(metaLongAt-1) * step, int64(metaLongAt) * step, ""},
		{store.EvTopicConfigChanged, "payments.orders", configAt, configAt, `"key":"retention.ms"`},
		{store.EvISRShrunk, "payments.orders/3", flapOut, flapOut, `"returned_after_ms":4100`},
		{store.EvBrokerLeft, "7", brokerLeft, brokerLeft, `"host":"kafka-b"`},
		{store.EvBrokerJoined, "7", int64(metaLeftAt) * step, int64(metaCaptures-1) * step, ""},
	}
	evs := readMeta(t, data, metaEnd)
	if len(evs) != len(want) {
		var got []string
		for _, e := range evs {
			got = append(got, e.Type+" "+e.Subject)
		}
		t.Fatalf("%d events, want %d: %s", len(evs), len(want), strings.Join(got, ", "))
	}
	for i, w := range want {
		e := evs[len(evs)-1-i] // newest first
		if e.Type != w.typ || e.Subject != w.subject || e.TsLo != t0+w.lo || e.TsHi != t0+w.hi || !strings.Contains(string(e.Details), w.details) {
			t.Errorf("line %d: %s %s ]%d, %d] %s\nwant %s %s ]%d, %d] with %s", i, e.Type, e.Subject, e.TsLo-t0, e.TsHi-t0, e.Details, w.typ, w.subject, w.lo, w.hi, w.details)
		}
	}
	for _, e := range evs {
		if e.Type == store.EvISRShrunk && !strings.Contains(string(e.Details), `"removed":[7]`) {
			t.Errorf("the flap does not name broker 7: %s", e.Details)
		}
	}
	// The change of configuration is told as the maquette does: from a week to three days.
	for _, e := range evs {
		if e.Type != store.EvTopicConfigChanged {
			continue
		}
		var d struct {
			Changes []map[string]string `json:"changes"`
		}
		if err := json.Unmarshal(e.Details, &d); err != nil || len(d.Changes) != 1 || d.Changes[0]["from"] != "604800000" || d.Changes[0]["to"] != "259200000" {
			t.Errorf("configuration %s (%v)", e.Details, err)
		}
	}
}

// What the seed writes ends where the simulated cluster stands: a capture of the cluster adds no event.
func TestACaptureOfTheSimulatedClusterAddsNothingToTheJournalOfMeta(t *testing.T) {
	ctx := context.Background()
	data := t.TempDir()
	if err := seedMeta(ctx, data, "meta", metaEnd); err != nil {
		t.Fatal(err)
	}
	ret := config.Retention{Fine: 3 * time.Hour, Coarse: 72 * time.Hour, Aggregates: 15 * 24 * time.Hour, Topology: 15 * 24 * time.Hour}
	h, err := store.OpenHistory(ctx, data, "meta", clock.NewManual(metaEnd.Add(time.Minute)), ret)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	sc, err := sim.New("meta", clock.Real{})
	if err != nil {
		t.Fatal(err)
	}
	topo, err := sc.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	topo.At = metaEnd.Add(30 * time.Second).UnixMilli()
	topo.Config.At = topo.At
	_, evs, err := h.Ingest(ctx, topo, store.CaptureOK, time.Second)
	if err != nil || len(evs) != 0 {
		t.Errorf("a capture of the simulated cluster writes %d events (%v): %+v", len(evs), err, evs)
	}
}

// The script needs its eighteen minutes in the week of its last capture.
func TestTheScriptOfMetaRefusesTheFirstMinutesOfTheWeek(t *testing.T) {
	err := seedMeta(context.Background(), t.TempDir(), "meta", time.Date(2026, 11, 9, 0, 5, 0, 0, time.UTC))
	if err == nil || !strings.Contains(err.Error(), "first minutes of the week") {
		t.Errorf("error %v", err)
	}
}
