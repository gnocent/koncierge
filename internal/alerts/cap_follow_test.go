package alerts

import (
	"testing"
	"time"
)

func (r *rig) deliveryRows() int {
	r.t.Helper()
	var n int
	if err := r.st.Meta.QueryRowContext(r.ctx, `SELECT count(*) FROM alert_delivery`).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

// What follows a start kept by the cap waits for it; a warning kept then a severe start of the same episode:
// the severe one goes at once, alone, and the kept start and its comment are gone.
func TestCapFollowsAndSevereReplacesTheKeptStart(t *testing.T) {
	r := newRig(t)
	r.capRig(1)
	r.queue(PhaseStart, "warn", "a", 1) // the one message of the hour
	r.queue(PhaseStart, "warn", "b", 7)
	r.queue(PhaseComment, "warn", "b", 7)
	r.e.Deliver(r.ctx)
	r.e.Deliver(r.ctx)
	if got := r.sentCount(); got != 1 {
		t.Fatalf("sent %d, want 1: the comment must wait for its start", got)
	}
	if n, _, _ := r.st.Capped(r.ctx, "webhook"); n != 1 {
		t.Fatalf("kept %d, want the start of b", n)
	}
	before := r.deliveryRows()
	r.queue(PhaseStart, "severe", "b", 7)
	r.e.Deliver(r.ctx)
	if got := r.phases(); got != "a:start b:start" {
		t.Fatalf("phases: %s", got)
	}
	r.mu.Lock()
	last := r.got[len(r.got)-1]
	r.mu.Unlock()
	if last.Severity != "severe" || last.ID != "b" {
		t.Fatalf("last: %+v", last)
	}
	var left int
	if err := r.st.Meta.QueryRowContext(r.ctx, `SELECT count(*) FROM alert_outbox`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("lines left: %d %v", left, err)
	}
	if r.deliveryRows() != before {
		t.Fatal("alert_delivery touched by the cap")
	}
	r.clk.Advance(time.Hour)
	r.e.Deliver(r.ctx)
	if got := r.sentCount(); got != 2 {
		t.Fatalf("a kept start came back: %d sent", got)
	}
}
