package clusters

import (
	"context"
	"fmt"
	"testing"
	"time"

	connecthistory "koncierge/internal/connect/history"
	"koncierge/internal/store"
)

func after(state string, tasks ...string) *connecthistory.After {
	a := &connecthistory.After{State: state, Worker: "w1"}
	for i, s := range tasks {
		a.Tasks = append(a.Tasks, connecthistory.TaskAfter{ID: i, State: s, Worker: "w1"})
	}
	return a
}

func kinds(segs []connectSegment) string {
	s := ""
	for _, g := range segs {
		s += fmt.Sprintf("%s:%s[%d-%d] ", g.Kind, g.State, g.From, g.To)
	}
	return s
}

// Before the first event nothing is known, between it and the first complete reading only the failures were written, and
// after it every state is known from the last event; a gap is a gap, and never the state before it.
func TestConnectSegmentsSayWhatIsNotKnown(t *testing.T) {
	in := segInput{From: 0, To: 1000, JournalFrom: 200, CompleteFrom: 500, Events: []segEvent{
		{Type: store.EvConnectorFailed, ReadHi: 300},    // the first versions: no state
		{Type: store.EvConnectorRecovered, ReadHi: 400}, // and its end
		{Type: "first", ReadHi: 500, After: after("RUNNING", "RUNNING")},
		{Type: store.EvConnectorStateChanged, ReadLo: 590, ReadHi: 600, After: after("PAUSED", "PAUSED")},
		{Type: store.EvConnectorDeleted, ReadHi: 900, After: after("PAUSED", "PAUSED")},
	}, Gaps: []connectGapOut{{From: 700, To: 750, Reason: "unreachable"}}}
	got := kinds(buildSegments(in))
	want := "unknown:[0-200] partial:[200-300] partial:FAILED[300-400] partial:[400-500] state:RUNNING[500-600] state:PAUSED[600-700] gap:[700-750] state:PAUSED[750-900] absent:[900-1000] "
	if got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
}

// A window that holds more events than the answer starts again from the oldest event it has: "not loaded" before it, never "unknown".
func TestConnectSegmentsOfATruncatedWindowStartFromTheOldestEvent(t *testing.T) {
	in := segInput{From: 0, To: 100, JournalFrom: 1, CompleteFrom: 2, NotLoaded: true, Events: []segEvent{
		{Type: store.EvConnectorStateChanged, ReadHi: 60, After: after("PAUSED")},
	}}
	if got, want := kinds(buildSegments(in)), "not_loaded:[0-60] state:PAUSED[60-100] "; got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
	// A connector made in the window did not exist before.
	in = segInput{From: 0, To: 100, JournalFrom: 1, CompleteFrom: 2, Events: []segEvent{{Type: store.EvConnectorCreated, ReadHi: 40, After: after("RUNNING")}}}
	if got, want := kinds(buildSegments(in)), "unknown:[0-1] partial:[1-2] absent:[2-40] state:RUNNING[40-100] "; got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
}

// The route: 6,000 events make a truncated window and a frise that starts from the oldest event loaded; a connector that is gone
// answers 200 with what the history knew of it.
func TestTheHistoryRouteTellsATruncatedWindowAndADeletedConnector(t *testing.T) {
	h := newHistoryRig(t)
	ctx := context.Background()
	var evs []store.NewEvent
	base := t0.UnixMilli() + 1000 - 14*24*3600*1000
	for i := range 6000 {
		state := "RUNNING"
		if i%2 == 1 {
			state = "PAUSED"
		}
		evs = append(evs, store.NewEvent{Type: store.EvConnectorStateChanged, Severity: store.SevInfo, Subject: "main/orders-sink", Details: map[string]any{
			"connect": "main", "connector": "orders-sink", "read_lo": base + int64(i*200), "read_hi": base + int64(i*200+5), "after": map[string]any{"state": state, "tasks": []any{}}}})
	}
	if _, err := h.cluster().History().RecordEvents(ctx, 0, evs); err != nil {
		t.Fatal(err)
	}
	to := t0.UnixMilli() + 1000
	status, out := h.history(h.rita, fmt.Sprintf("?from=0&to=%d", to))
	if status != 400 { // 1970 to now is more than 15 days
		t.Fatalf("a window of 56 years: %d", status)
	}
	// The events are dated at the capture (t0): the window is the 15 days before it.
	status, out = h.history(h.rita, fmt.Sprintf("?from=%d&to=%d", to-15*24*3600*1000, to))
	if status != 200 || !out.Truncated || len(out.Segments) == 0 || out.Segments[0].Kind != segNotLoaded {
		t.Fatalf("%d truncated=%v segments=%+v", status, out.Truncated, out.Segments[:min(3, len(out.Segments))])
	}
	if out.LoadedFrom == 0 || out.Segments[0].To != out.LoadedFrom {
		t.Errorf("the frise does not start from the oldest event loaded: %d %+v", out.LoadedFrom, out.Segments[0])
	}
	// Deleted.
	h.event("connector.deleted", map[string]any{"connect": "main", "connector": "orders-sink", "read_lo": to - 500, "read_hi": to - 400, "first_ms": to - 9000, "type": "sink", "group": "connect-orders-sink",
		"by": "koncierge", "actor": "bob", "after": map[string]any{"state": "RUNNING", "tasks": []any{}}})
	_, out = h.history(h.rita, fmt.Sprintf("?from=%d&to=%d", to-3600*1000, to))
	if out.Deleted == nil || out.Deleted.Group != "connect-orders-sink" || out.Deleted.Type != "sink" || out.Deleted.At != to-400 {
		t.Errorf("deleted: %+v", out.Deleted)
	}
}

// The oldest event of a family is found in the weeks and the archive.
func TestTheOldestEventOfAFamily(t *testing.T) {
	h := newHistoryRig(t)
	ctx := context.Background()
	f := store.EventFilter{Types: connectorEventTypes, Subject: "main"}
	if _, found, err := h.cluster().History().OldestEvent(ctx, f); err != nil || found {
		t.Fatalf("with none: %v %v", found, err)
	}
	h.event("connector.failed", map[string]any{"connector": "orders-sink"})
	at, found, err := h.cluster().History().OldestEvent(ctx, f)
	if err != nil || !found || at != t0.UnixMilli() {
		t.Errorf("%d %v %v", at, found, err)
	}
	if _, found, _ := h.cluster().History().OldestEvent(ctx, store.EventFilter{Types: connectorEventTypes, Subject: "other"}); found {
		t.Error("the events of another Connect cluster")
	}
}

// The last event before the window may be one of the first versions (a failure or its end, with no state): the connector that has run
// since the first reading of v30 is not told absent, nor failed for ever; its state is the one that reading kept.
func TestAnEventOfTheFirstVersionsBeforeTheWindowDoesNotEmptyTheFrise(t *testing.T) {
	for _, typ := range []string{"connector.recovered", "connector.failed"} {
		t.Run(typ, func(t *testing.T) {
			h := newHistoryRig(t)
			ctx := context.Background()
			day := int64(24 * 3600 * 1000)
			h.event(typ, map[string]any{"connect": "main", "connector": "orders-sink", "state": "RUNNING"}) // dated at the capture, t0, no "after"
			first := t0.UnixMilli() + day                                                                   // the first reading of v30
			p := connecthistory.Prior{Name: "orders-sink", FirstMs: first, AtMs: first, WallMs: first, First: *after("RUNNING", "RUNNING"), After: *after("RUNNING", "RUNNING"), TraceDay: "2026-11-02"}
			row, err := p.Row("main")
			if err != nil {
				t.Fatal(err)
			}
			if err := h.cluster().History().PutConnectStates(ctx, []store.ConnectState{row}, store.ConnectRead{Connect: "main", SinceMs: first, OkMs: first}, nil); err != nil {
				t.Fatal(err)
			}
			now := t0.UnixMilli() + 5*day
			h.clk.Set(time.UnixMilli(now))
			h.rita = h.must("rita", localPassword) // the sessions of the days before are over
			status, out := h.history(h.rita, fmt.Sprintf("?from=%d&to=%d", now-3*day, now))
			if status != 200 || len(out.Segments) != 1 || out.Segments[0].Kind != segState || out.Segments[0].State != "RUNNING" || len(out.Segments[0].Tasks) != 1 {
				t.Fatalf("%d %s %+v", status, kinds(out.Segments), out.Segments)
			}
		})
	}
}

// A connector removed 20 days ago, outside the window, has its band: when, by whom, and until when its history can be read.
func TestAConnectorDeletedBeforeTheWindowStillHasItsBand(t *testing.T) {
	h := newHistoryRig(t)
	day := int64(24 * 3600 * 1000)
	id := h.audit(t0.UnixMilli()-1000, "bob", "action.connector.delete", "a/main/orders-sink")
	gone := t0.UnixMilli() - 500
	h.event("connector.deleted", map[string]any{"connect": "main", "connector": "orders-sink", "read_lo": gone - 30_000, "read_hi": gone, "first_ms": gone - 9*day, "type": "sink",
		"group": "connect-orders-sink", "by": "koncierge", "actor": "bob", "audit_id": id, "after": map[string]any{"state": "RUNNING", "tasks": []any{}}})
	now := t0.UnixMilli() + 20*day
	h.clk.Set(time.UnixMilli(now))
	h.oscar, h.rita = h.must("oscar", localPassword), h.must("rita", localPassword)
	q := fmt.Sprintf("?from=%d&to=%d", now-3*day, now)
	_, out := h.history(h.oscar, q)
	d := out.Deleted
	if d == nil || d.At != gone || d.By != "koncierge" || d.Actor != "bob" || d.AuditID != id || d.Group != "connect-orders-sink" || d.ReadableUntil != gone+180*day {
		t.Fatalf("an operator: %+v", d)
	}
	if _, out = h.history(h.rita, q); out.Deleted == nil || out.Deleted.AuditID != 0 || out.Deleted.Actor != "bob" {
		t.Errorf("a reader: %+v", out.Deleted)
	}
	if len(out.Segments) != 1 || out.Segments[0].Kind == segState {
		t.Errorf("a connector that is gone is not running: %s", kinds(out.Segments))
	}
}
