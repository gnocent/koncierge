package alerts

import "testing"

// An end kept by the cap, then the alert opens again severe: nothing is lost, the end goes before the new start.
// A start and an end kept of the episode before go too, in their order.
func TestCapSevereReopeningReleasesTheEpisodeBefore(t *testing.T) {
	r := newRig(t)
	r.capRig(1)
	r.queue(PhaseStart, "warn", "b", 1) // the one message of the hour
	r.e.Deliver(r.ctx)
	r.queue(PhaseEnd, "warn", "b", 1) // kept
	r.queue(PhaseStart, "warn", "c", 1)
	r.queue(PhaseEnd, "warn", "c", 1)
	r.e.Deliver(r.ctx)
	if n, _, _ := r.st.Capped(r.ctx, "webhook"); n != 2 {
		t.Fatalf("kept %d, want the end of b and the start of c", n)
	}
	if got := r.sentCount(); got != 1 {
		t.Fatalf("sent %d", got)
	}
	r.queue(PhaseStart, "severe", "b", 2)
	r.queue(PhaseStart, "severe", "c", 2)
	r.e.Deliver(r.ctx)
	want := "b:start b:end c:start c:end b:start c:start"
	if got := r.phases(); got != want {
		t.Fatalf("order %q, want %q", got, want)
	}
	var left int
	if err := r.st.Meta.QueryRowContext(r.ctx, `SELECT count(*) FROM alert_outbox`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("lines left: %d %v", left, err)
	}
}
