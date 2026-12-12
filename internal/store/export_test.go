package store

import (
	"context"
	"testing"
	"time"
)

// The audit trail is read forward by id, and what the export begins from is the
// id before the first entry of its date.
func TestAuditsAfterAndBefore(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	if head := headOf(t, st, tableAudit); head != 0 {
		t.Fatalf("head of an empty trail: %d", head)
	}
	if id, err := st.AuditBefore(ctx, clk.Now().UnixMilli()); err != nil || id != 0 {
		t.Fatalf("before the first entry of an empty trail: %d %v", id, err)
	}
	for i := 0; i < 5; i++ {
		if err := st.Audit(ctx, "alice", "login", "", map[string]any{"n": i}); err != nil {
			t.Fatal(err)
		}
		clk.Advance(time.Minute)
	}
	page, err := st.AuditsAfter(ctx, 2, 2)
	if err != nil || len(page) != 2 || page[0].ID != 3 || page[1].ID != 4 || string(page[0].Details) != `{"n":2}` {
		t.Fatalf("after 2: %+v %v", page, err)
	}
	if page, _ = st.AuditsAfter(ctx, 5, 10); len(page) != 0 {
		t.Errorf("after the last: %+v", page)
	}
	if head := headOf(t, st, tableAudit); head != 5 {
		t.Errorf("head %d", head)
	}
	// Entry 3 was written two minutes after the start.
	third := t0.Add(2 * time.Minute).UnixMilli()
	for at, want := range map[int64]int64{t0.UnixMilli(): 0, third: 2, third + 1: 3, clk.Now().UnixMilli(): 5} {
		if id, err := st.AuditBefore(ctx, at); err != nil || id != want {
			t.Errorf("before %d: %d %v, want %d", at, id, err, want)
		}
	}
	// Pruned from the start, the id before the first entry still leaves none out.
	if n, err := st.PruneAudit(ctx, third); err != nil || n != 2 {
		t.Fatalf("pruned %d %v", n, err)
	}
	if id, err := st.AuditBefore(ctx, t0.UnixMilli()); err != nil || id != 2 {
		t.Errorf("before the first date of a pruned trail: %d %v", id, err)
	}
}

// A phase of an alert is journaled with the notifications, in one step, and with
// no channel at all.
func TestNotifyJournalsThePhase(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	now := clk.Now().UnixMilli()
	if err := st.Notify(ctx, "prod", nil, []byte(`{"phase":"start"}`), now); err != nil {
		t.Fatal(err)
	}
	if err := st.Notify(ctx, "prod", []string{"webhook", "mail"}, []byte(`{"phase":"end"}`), now+1000); err != nil {
		t.Fatal(err)
	}
	events, err := st.AlertEventsAfter(ctx, 0, 10)
	if err != nil || len(events) != 2 || events[0].Cluster != "prod" || events[0].Ts != now || string(events[1].Payload) != `{"phase":"end"}` {
		t.Fatalf("journal: %+v %v", events, err)
	}
	due, _ := st.Due(ctx, now+1000, 10)
	if len(due) != 2 {
		t.Errorf("%d notifications queued for two channels and one phase", len(due))
	}
	// A notification that is sent leaves the outbox and not the journal.
	for _, o := range due {
		st.Sent(ctx, o.ID)
	}
	if events, _ = st.AlertEventsAfter(ctx, 1, 10); len(events) != 1 || events[0].ID != 2 {
		t.Errorf("after the sends: %+v", events)
	}
	if id, err := st.AlertEventBefore(ctx, now+500); err != nil || id != 1 {
		t.Errorf("before: %d %v", id, err)
	}
	if head := headOf(t, st, tableAlertEvent); head != 2 {
		t.Errorf("head %d", head)
	}
	// It keeps as long as the audit trail.
	if _, err := st.PruneAudit(ctx, now+500); err != nil {
		t.Fatal(err)
	}
	if events, _ = st.AlertEventsAfter(ctx, 0, 10); len(events) != 1 || events[0].ID != 2 {
		t.Errorf("after the pruning: %+v", events)
	}
}

func TestExportCursor(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	if _, _, ok, err := st.ExportCursor(ctx, "otlp", "audit"); ok || err != nil {
		t.Fatalf("a place out of nothing: %v %v", ok, err)
	}
	if err := st.SaveExportCursor(ctx, "otlp", "history/prod", 1000, 7); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveExportCursor(ctx, "elastic", "history/prod", 5, 1); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveExportCursor(ctx, "otlp", "history/prod", 2000, 9); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		target, stream string
		ts, id         int64
	}{{"otlp", "history/prod", 2000, 9}, {"elastic", "history/prod", 5, 1}} {
		ts, id, ok, err := st.ExportCursor(ctx, tc.target, tc.stream)
		if err != nil || !ok || ts != tc.ts || id != tc.id {
			t.Errorf("%s %s: %d %d %v %v", tc.target, tc.stream, ts, id, ok, err)
		}
	}
}
