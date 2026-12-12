package alerts

import (
	"strings"
	"testing"
	"time"

	"koncierge/internal/diag"
)

// cappedRoot opens a root (a warning, the cap of the webhook is one message an hour, and a filler used it) and a
// linked alert held back behind it. The start of the root waits in the queue, kept by the cap.
func (r *rig) cappedRoot() (root diag.Issue, episode int64) {
	r.t.Helper()
	root = rack
	root.Severity = diag.Warn
	r.capRig(1)
	r.queue(PhaseStart, "warn", "filler", 0)
	r.e.Deliver(r.ctx)
	r.rootThen(root, lag)
	if n, _, _ := r.st.Capped(r.ctx, "webhook"); n != 1 {
		r.t.Fatalf("the cap keeps %d lines, want the start of the root", n)
	}
	if h := r.stored(lag.ID).Link.Held; len(h) != 1 || h[0] != ChannelWebhook {
		r.t.Fatalf("the linked alert is held on %v", h)
	}
	return root, r.episodes("open")[0].ID
}

func (r *rig) linkedHeld() bool {
	r.t.Helper()
	return len(r.stored(lag.ID).Link.Held) == 1 && !strings.Contains(r.phases(), lag.ID+":start")
}

// The start of a root kept by the cap stands in the queue, then in the digest that took it, while the channel
// does not answer: its linked alerts are not released. The digest given up, the root stands no more and they go.
func TestRootKeptByTheCapHoldsItsLinkedAlertsUntilTheDigestIsGivenUp(t *testing.T) {
	r := newRig(t)
	root, _ := r.cappedRoot()
	r.clk.Advance(time.Minute)
	r.tick(root, lag)
	if !r.linkedHeld() {
		t.Fatalf("released while the start is kept by the cap: %s", r.phases())
	}
	r.clk.Advance(time.Hour)
	r.mu.Lock()
	r.code = 500
	r.mu.Unlock()
	r.tick(root, lag) // the digest is made and fails
	if d, o := r.outboxPhases(); d != 1 || o != 0 {
		t.Fatalf("queue: %d digests, %d others", d, o)
	}
	r.clk.Advance(time.Minute)
	r.tick(root, lag) // the state is judged again with the digest queued
	if !r.linkedHeld() {
		t.Fatalf("released while the digest is queued: %s", r.phases())
	}
	for i := 0; i < 2*maxTries; i++ {
		if d, _ := r.outboxPhases(); d == 0 {
			break
		}
		r.clk.Advance(61 * time.Minute)
		r.e.Deliver(r.ctx)
	}
	if d, _ := r.outboxPhases(); d != 0 {
		t.Fatalf("the digest was not given up: %d", d)
	}
	r.mu.Lock()
	r.code = 200
	r.mu.Unlock()
	r.tick(root, lag)
	if !strings.Contains(r.phases(), lag.ID+":start") {
		t.Fatalf("the linked alert is not released once its root stands no more: %s", r.phases())
	}
	if h := r.stored(lag.ID).Link.Held; len(h) != 0 {
		t.Fatalf("still held: %v", h)
	}
}

// A digest that went has told the start of the root: its linked alerts stay held.
func TestRootToldByADigestKeepsItsLinkedAlertsHeld(t *testing.T) {
	r := newRig(t)
	root, _ := r.cappedRoot()
	r.clk.Advance(time.Hour)
	r.tick(root, lag)
	if got := r.digestsGot(); len(got) != 1 || got[0].Digest.Top[0].Linked != 1 {
		t.Fatalf("digests: %+v", got)
	}
	if !r.linkedHeld() {
		t.Fatalf("released after the digest went: %s", r.phases())
	}
}
