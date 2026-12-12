package alerts

import (
	"testing"
	"time"

	"koncierge/internal/diag"
)

// A severe message and a request of approval go past the cap; the severe one counts, so the next ordinary one is kept.
func TestCapLetsSevereAndApprovalsPass(t *testing.T) {
	r := newRig(t)
	r.capRig(1)
	r.queue(PhaseStart, "warn", "a", 0)
	r.queue(PhaseStart, "severe", "b", 0)
	r.queue(PhaseStart, "severe", "c", 0)
	r.queue(PhaseApproval, "info", "approval:1", 0)
	r.queue(PhaseStart, "warn", "d", 0)
	r.e.Deliver(r.ctx)
	if got := r.sentCount(); got != 4 {
		t.Fatalf("sent %d, want 4 (a, the two severe, the approval)", got)
	}
	if n, _, _ := r.st.Capped(r.ctx, "webhook"); n != 1 {
		t.Fatalf("kept %d, want the ordinary d", n)
	}
	if got, err := r.st.SentInHour(r.ctx, "webhook", time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC).UnixMilli()); err != nil || got != 4 {
		t.Fatalf("count of the hour: %d %v (the severe ones count)", got, err)
	}
}

// An event is counted and kept like the others.
func TestCapKeepsAnEvent(t *testing.T) {
	r := newRig(t)
	r.capRig(1)
	r.queue(PhaseEvent, "warn", "event:r1", 0)
	r.queue(PhaseEvent, "warn", "event:r2", 0)
	r.e.Deliver(r.ctx)
	if got := r.sentCount(); got != 1 {
		t.Fatalf("sent %d, want 1", got)
	}
	if n, _, _ := r.st.Capped(r.ctx, "webhook"); n != 1 {
		t.Fatalf("kept %d, want 1", n)
	}
}

// A reminder kept by the cap stays in the queue: the next look does not queue another one.
func TestCapKeepsOneReminderInTheQueue(t *testing.T) {
	r := newRig(t)
	r.setNotify(everyCapped(15*time.Minute, 1))
	r.opened(risk) // the start is the one message of the hour
	r.clk.Advance(16 * time.Minute)
	r.tick(risk)
	r.remind()
	if r.count(PhaseReminder) != 0 {
		t.Fatal("a reminder passed the cap")
	}
	if n, _, _ := r.st.Capped(r.ctx, "webhook"); n != 1 {
		t.Fatalf("kept %d, want the reminder", n)
	}
	for range 3 {
		r.clk.Advance(5 * time.Minute)
		r.tick(risk)
		r.remind()
	}
	if n, _, _ := r.st.Capped(r.ctx, "webhook"); n != 1 {
		t.Fatalf("%d lines kept, want one reminder", n)
	}
	var queued int
	if err := r.st.Meta.QueryRowContext(r.ctx, `SELECT count(*) FROM alert_outbox WHERE json_extract(payload, '$.phase') = 'reminder'`).Scan(&queued); err != nil || queued != 1 {
		t.Fatalf("reminders in the queue: %d %v", queued, err)
	}
}

// A reminder of a warn alert kept by the cap does not hold back the reminder of a severe alert opened after it:
// it is replaced, and the severe one leaves outside the cap.
func TestCappedReminderDoesNotBlockASevereOne(t *testing.T) {
	r := newRig(t)
	r.setNotify(everyCapped(15*time.Minute, 1))
	r.opened(risk)
	r.clk.Advance(16 * time.Minute)
	r.tick(risk)
	r.remind()
	if n, _, _ := r.st.Capped(r.ctx, "webhook"); n != 1 {
		t.Fatalf("kept %d, want the warn reminder", n)
	}
	grave := diag.Issue{ID: "group_stuck:g", Kind: diag.KindGroupStuck, Severity: diag.Severe, Subject: "g", Total: 1}
	r.tick(risk, grave)
	r.clk.Advance(3 * time.Minute)
	r.tick(risk, grave)
	r.clk.Advance(16 * time.Minute)
	r.tick(risk, grave)
	r.remind()
	r.e.Deliver(r.ctx)
	var severe int
	if err := r.st.Meta.QueryRowContext(r.ctx, `SELECT count(*) FROM alert_outbox WHERE json_extract(payload, '$.phase') = 'reminder' AND held = 0`).Scan(&severe); err != nil || severe == 0 && r.count(PhaseReminder) == 0 {
		t.Fatalf("no severe reminder queued or sent: %d %v", severe, err)
	}
	if n, _, _ := r.st.Capped(r.ctx, "webhook"); n != 0 {
		t.Fatalf("%d lines still kept, want the warn reminder replaced", n)
	}
}
