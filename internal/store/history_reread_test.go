package store

import (
	"context"
	"strings"
	"testing"
)

// A trace written under an older mask is read through the current one, by the pages and by the exports.
func TestAnOldTraceIsMaskedWhenRead(t *testing.T) {
	e := newHEnv(t)
	ctx := context.Background()
	e.ingest(baseTopo(hist0.UnixMilli()), CaptureOK)
	old := "refused trustStorePassword=Old-secret-1"
	if ok, err := e.h.RecordEvents(ctx, hist0.UnixMilli(), []NewEvent{{Type: EvConnectorFailed, Severity: SevWarn, Subject: "c/n", Details: map[string]any{
		"trace": old, "trace_full": old + "\nCaused by: redis://:Old-secret-2@h", "read_hi": 1782000000123,
		"tasks": []any{map[string]any{"id": 0, "trace": old}},
	}}}); !ok || err != nil {
		t.Fatal(ok, err)
	}
	evs, _, err := e.h.Events(ctx, 0, 1<<62, []string{EvConnectorFailed}, 10, nil)
	if err != nil || len(evs) != 1 {
		t.Fatal(len(evs), err)
	}
	after, err := e.h.EventsAfter(ctx, EventCursor{}, 1000)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range append(evs, after.Events...) {
		if s := string(ev.Details); strings.Contains(s, "Old-secret") {
			t.Errorf("in clear: %s", s)
		} else if ev.Type == EvConnectorFailed && !strings.Contains(s, "1782000000123") {
			t.Errorf("the rest is changed: %s", s)
		}
	}
}

// The text is searched in what is shown: a secret masked at reading is not guessed piece by piece.
func TestASearchDoesNotReadTheUnmaskedTrace(t *testing.T) {
	e := newHEnv(t)
	ctx := context.Background()
	e.ingest(baseTopo(hist0.UnixMilli()), CaptureOK)
	if ok, err := e.h.RecordEvents(ctx, hist0.UnixMilli(), []NewEvent{{Type: EvConnectorFailed, Severity: SevWarn, Subject: "c/n",
		Details: map[string]any{"trace": "refused trustStorePassword=Old-secret-1"}}}); !ok || err != nil {
		t.Fatal(ok, err)
	}
	for text, want := range map[string]int{"Old-sec": 0, "refused": 1} {
		for _, budget := range []int{0, 100} {
			f := EventFilter{Types: []string{EvConnectorFailed}, Text: text, Budget: budget}
			evs, _, err := e.h.SearchEvents(ctx, 0, 1<<62, f, 10, nil)
			if err != nil || len(evs) != want {
				t.Errorf("%s, budget %d: %d events (%v), want %d", text, budget, len(evs), err, want)
			}
		}
		n, _, err := e.h.CountEvents(ctx, 0, 1<<62, EventFilter{Types: []string{EvConnectorFailed}, Text: text})
		if err != nil || n != want {
			t.Errorf("%s: count %d (%v), want %d", text, n, err, want)
		}
	}
}

// So are the values of a setting that changed.
func TestAnOldSettingIsMaskedWhenRead(t *testing.T) {
	e := newHEnv(t)
	ctx := context.Background()
	e.ingest(baseTopo(hist0.UnixMilli()), CaptureOK)
	if ok, err := e.h.RecordEvents(ctx, hist0.UnixMilli(), []NewEvent{{Type: EvConnectorConfigChange, Severity: SevInfo, Subject: "c/n", Details: map[string]any{
		"changed": []any{map[string]any{"key": "connection.url", "before": "https://es1,https://admin:Old-secret-1@es2", "after": "https://es1,https://admin:Old-secret-2@es2"},
			map[string]any{"key": "tasks.max", "before": "2", "after": "4"}},
	}}}); !ok || err != nil {
		t.Fatal(ok, err)
	}
	evs, _, err := e.h.Events(ctx, 0, 1<<62, []string{EvConnectorConfigChange}, 10, nil)
	if err != nil || len(evs) != 1 {
		t.Fatal(len(evs), err)
	}
	s := string(evs[0].Details)
	if strings.Contains(s, "Old-secret") {
		t.Errorf("in clear: %s", s)
	}
	if !strings.Contains(s, `"tasks.max"`) || !strings.Contains(s, `"4"`) || !strings.Contains(s, "es2") {
		t.Errorf("the rest is changed: %s", s)
	}
	for text, want := range map[string]int{"Old-sec": 0, "tasks.max": 1} {
		if n, _, err := e.h.CountEvents(ctx, 0, 1<<62, EventFilter{Types: []string{EvConnectorConfigChange}, Text: text}); err != nil || n != want {
			t.Errorf("%s: count %d (%v), want %d", text, n, err, want)
		}
	}
}
