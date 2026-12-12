package alerts

import (
	"testing"
	"time"
)

func (r *rig) webhookState() (failing bool, since int64, reason string, notReached int) {
	r.t.Helper()
	states, err := r.st.ChannelStates(r.ctx, nil)
	if err != nil {
		r.t.Fatal(err)
	}
	s, ok := states["webhook"]
	return ok, s.FailingSince, s.Reason, s.NotReached
}

// A digest that fails says its channel fails while it waits for a new try, and still after it is given up.
func TestDigestFailingShowsInTheStateOfTheChannel(t *testing.T) {
	r := newRig(t)
	r.capRig(1)
	e0, e1, e2 := r.episode("a1"), r.episode("a2"), r.episode("a3")
	r.queueIn("c1", PhaseStart, "warn", "a1", e0)
	r.queueIn("c1", PhaseStart, "warn", "a2", e1)
	r.queueIn("c1", PhaseStart, "warn", "a3", e2)
	r.e.Deliver(r.ctx)
	if failing, _, _, _ := r.webhookState(); failing {
		t.Fatal("the channel fails before the digest is tried")
	}
	r.clk.Advance(time.Hour)
	r.mu.Lock()
	r.code = 500
	r.mu.Unlock()
	r.e.Deliver(r.ctx)
	failing, since, reason, notReached := r.webhookState()
	if !failing || since == 0 || reason == "" || notReached != 2 {
		t.Fatalf("waiting for a new try: failing %v since %d reason %q not reached %d", failing, since, reason, notReached)
	}
	for i := 0; i < maxTries+2; i++ {
		r.clk.Advance(time.Hour)
		r.e.Deliver(r.ctx)
	}
	if d, _ := r.outboxPhases(); d != 0 {
		t.Fatalf("%d digests still queued, not given up", d)
	}
	if failing, _, reason, notReached := r.webhookState(); !failing || reason == "" || notReached != 2 {
		t.Fatalf("given up: failing %v reason %q not reached %d", failing, reason, notReached)
	}
}
