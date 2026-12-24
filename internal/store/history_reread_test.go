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
}
