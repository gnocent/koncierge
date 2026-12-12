package store

import (
	"testing"
	"time"
)

// An event that no capture means is dated at the last capture, appears in the
// journal and in the stream the export follows, and leaves the captures to come
// as they were: they are not refused, and the state they rebuild is the same.
func TestRecordEventOutsideACapture(t *testing.T) {
	e := newHEnv(t)

	// Before the first capture there is no date to give.
	if ok, err := e.h.RecordEvent(e.ctx, EvConnectorFailed, SevWarn, "main/orders-sink", 0, map[string]any{"x": 1}); ok || err != nil {
		t.Fatalf("before any capture: %v %v", ok, err)
	}

	first := baseTopo(hist0.UnixMilli())
	e.ingest(first, CaptureOK)
	second := next(first, 30*time.Second)
	e.ingest(second, CaptureOK)

	details := map[string]any{"connect": "main", "connector": "orders-sink", "failed_tasks": 1}
	ok, err := e.h.RecordEvent(e.ctx, EvConnectorFailed, SevWarn, "main/orders-sink", first.At, details)
	if err != nil || !ok {
		t.Fatalf("record: %v %v", ok, err)
	}
	// The journal has it, dated at the last capture, from the date the old state was seen.
	evs, _, err := e.h.Events(e.ctx, 0, second.At+60_000, []string{EvConnectorFailed}, 10, nil)
	if err != nil || len(evs) != 1 {
		t.Fatalf("events: %+v %v", evs, err)
	}
	if got := evs[0]; got.TsHi != second.At || got.TsLo != first.At || got.Severity != SevWarn || got.Subject != "main/orders-sink" || got.Type != "connector.failed" || string(got.Details) != `{"connect":"main","connector":"orders-sink","failed_tasks":1}` {
		t.Errorf("event: %+v (%s)", got, got.Details)
	}
	// The stream of the export has it too, in its place.
	fw, err := e.h.EventsAfter(e.ctx, EventCursor{}, 100)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ev := range fw.Events {
		found = found || ev.Type == EvConnectorFailed
	}
	if !found {
		t.Errorf("not in the stream: %+v", fw.Events)
	}

	// The next capture is taken, with its own events, and the state is as it was.
	third := next(second, 30*time.Second)
	third.Topic("orders").Partitions[0].Leader = 5
	_, got := e.ingest(third, CaptureOK)
	wantEvents(t, got, EvLeaderChanged)
	e.assertState(third)

	// A second event in the same capture, a recovery, keeps its order, and survives a restart.
	if ok, err := e.h.RecordEvent(e.ctx, EvConnectorRecovered, SevInfo, "main/orders-sink", second.At, nil); err != nil || !ok {
		t.Fatalf("recovery: %v %v", ok, err)
	}
	e.reopen()
	evs, _, err = e.h.Events(e.ctx, 0, third.At+60_000, []string{EvConnectorFailed, EvConnectorRecovered}, 10, nil)
	if err != nil || len(evs) != 2 || evs[0].Type != EvConnectorRecovered || evs[0].TsHi != third.At || evs[1].Type != EvConnectorFailed {
		t.Errorf("after a restart: %+v %v", evs, err)
	}
	// And the captures go on after the restart.
	fourth := next(third, 30*time.Second)
	e.ingest(fourth, CaptureOK)
	e.assertState(fourth)
}

// Events written together are all in or none: one that cannot be written leaves nothing of the ones before
// it, so that a caller that tries again does not write them twice.
func TestRecordEventsAreAllOrNone(t *testing.T) {
	e := newHEnv(t)
	if ok, err := e.h.RecordEvents(e.ctx, 0, []NewEvent{{EvConnectorFailed, SevWarn, "a", nil}}); ok || err != nil {
		t.Fatalf("before any capture: %v %v", ok, err)
	}
	first := baseTopo(hist0.UnixMilli())
	e.ingest(first, CaptureOK)
	count := func() int {
		evs, _, err := e.h.Events(e.ctx, 0, first.At+60_000, []string{EvConnectorFailed, EvConnectorRecovered}, 10, nil)
		if err != nil {
			t.Fatal(err)
		}
		return len(evs)
	}
	bad := []NewEvent{{EvConnectorFailed, SevWarn, "a", nil}, {EvConnectorFailed, SevWarn, "b", nil}, {EvConnectorRecovered, SevInfo, "c", make(chan int)}}
	if ok, err := e.h.RecordEvents(e.ctx, first.At, bad); ok || err == nil {
		t.Fatalf("an event that cannot be written: %v %v", ok, err)
	}
	if n := count(); n != 0 {
		t.Fatalf("%d events written before the one that failed", n)
	}
	if ok, err := e.h.RecordEvents(e.ctx, first.At, bad[:2]); !ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
	if n := count(); n != 2 {
		t.Fatalf("%d events", n)
	}
}
