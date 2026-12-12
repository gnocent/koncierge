package alerts

import (
	"database/sql"
	"errors"
	"testing"
	"time"
)

// delivery reads what the page knows of an episode on the webhook: rows (0 or 1), the first send, the sends, the class of error.
func (r *rig) delivery(episode int64) (rows int, first int64, sent int, class string) {
	r.t.Helper()
	err := r.st.Meta.QueryRowContext(r.ctx, `SELECT 1, first_ms, sent, error_class FROM alert_delivery WHERE episode = ? AND channel = 'webhook'`, episode).Scan(&rows, &first, &sent, &class)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		r.t.Fatal(err)
	}
	return
}

func (r *rig) wantToldOnce(e int64, what string) {
	r.t.Helper()
	if rows, first, sent, class := r.delivery(e); rows != 1 || first == 0 || sent != 1 || class != "" {
		r.t.Fatalf("%s: rows %d first %d sent %d class %q", what, rows, first, sent, class)
	}
}

func (r *rig) wantNothingNoted(what string, episodes ...int64) {
	r.t.Helper()
	for _, e := range episodes {
		if rows, _, _, _ := r.delivery(e); rows != 0 {
			r.t.Fatalf("%s: episode %d is noted", what, e)
		}
	}
}

// The episodes of a digest are noted once, when it is received: not before, not for the message that went.
func TestDigestNotesItsEpisodesOnceWhenReceived(t *testing.T) {
	r := newRig(t)
	r.capRig(1)
	e0, e1, e2 := r.episode("a1"), r.episode("a2"), r.episode("a3")
	r.queueIn("c1", PhaseStart, "warn", "a1", e0)
	r.queueIn("c1", PhaseStart, "warn", "a2", e1)
	r.queueIn("c1", PhaseStart, "warn", "a3", e2)
	r.e.Deliver(r.ctx)
	r.wantToldOnce(e0, "the message that went")
	r.wantNothingNoted("kept by the cap", e1, e2)
	r.clk.Advance(time.Hour)
	r.e.Deliver(r.ctx)
	r.e.Deliver(r.ctx)
	r.wantToldOnce(e1, "digest")
	r.wantToldOnce(e2, "digest")
	r.wantToldOnce(e0, "untouched by the digest")
}

// A digest that fails notes nothing; once the channel is back it goes and notes each episode once.
func TestDigestThatFailsNotesNothing(t *testing.T) {
	r := newRig(t)
	r.capRig(1)
	e0, e1, e2 := r.episode("a1"), r.episode("a2"), r.episode("a3")
	r.queueIn("c1", PhaseStart, "warn", "a1", e0)
	r.queueIn("c1", PhaseStart, "warn", "a2", e1)
	r.queueIn("c1", PhaseStart, "warn", "a3", e2)
	r.e.Deliver(r.ctx)
	r.clk.Advance(time.Hour)
	r.mu.Lock()
	r.code = 500
	r.mu.Unlock()
	for i := 0; i < 3; i++ {
		r.e.Deliver(r.ctx)
		r.clk.Advance(10 * time.Minute)
	}
	if d, _ := r.outboxPhases(); d != 1 {
		t.Fatalf("%d digests in the queue", d)
	}
	r.wantNothingNoted("channel down", e1, e2)
	r.mu.Lock()
	r.code = 200
	r.mu.Unlock()
	r.clk.Advance(time.Hour)
	r.e.Deliver(r.ctx)
	r.wantToldOnce(e1, "channel back")
	r.wantToldOnce(e2, "channel back")
}

// The cap lifted in the hour: what goes is noted at once, what was kept only with the digest.
func TestDigestAfterTheCapIsLiftedNotesWhatWentAndWhatWasKept(t *testing.T) {
	r := newRig(t)
	r.capRig(1)
	e0, e1, e2 := r.episode("a1"), r.episode("a2"), r.episode("a3")
	r.queueIn("c1", PhaseStart, "warn", "a1", e0)
	r.queueIn("c1", PhaseStart, "warn", "a2", e1)
	r.e.Deliver(r.ctx)
	r.capRig(0)
	r.queueIn("c1", PhaseStart, "warn", "a3", e2)
	r.e.Deliver(r.ctx)
	r.wantToldOnce(e2, "went once the cap was lifted")
	r.wantNothingNoted("kept until the end of the hour", e1)
	r.clk.Advance(time.Hour)
	r.e.Deliver(r.ctx)
	r.wantToldOnce(e1, "digest")
	r.wantToldOnce(e2, "not noted again by the digest")
}
