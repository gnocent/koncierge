package alerts

import (
	"testing"
	"time"
)

func (r *rig) episode(alert string) int64 {
	r.t.Helper()
	res, err := r.st.Meta.ExecContext(r.ctx, `INSERT INTO alert_episode(cluster, alert, kind, severity, opened_ms) VALUES ('c1', ?, 'k', 'warn', 1)`, alert)
	if err != nil {
		r.t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

// A channel down at the top of the hour and the alert over between two tries: the digest that goes says it over,
// never going on. One still going on stays so.
func TestDigestTellsOverWhatEndedWhileItWaited(t *testing.T) {
	r := newRig(t)
	r.capRig(1)
	e0, e1, e2 := r.episode("a1"), r.episode("a2"), r.episode("a3")
	r.queueIn("c1", PhaseStart, "warn", "a1", e0) // the one message of the hour
	r.queueIn("c1", PhaseStart, "warn", "a2", e1)
	r.queueIn("c1", PhaseStart, "warn", "a3", e2)
	r.e.Deliver(r.ctx)
	r.clk.Advance(time.Hour)
	r.mu.Lock()
	r.code = 500
	r.mu.Unlock()
	r.e.Deliver(r.ctx) // the digest is made and fails
	if d, _ := r.outboxPhases(); d != 1 {
		t.Fatalf("%d digests in the queue", d)
	}
	if _, err := r.st.Meta.ExecContext(r.ctx, `UPDATE alert_episode SET closed_ms = 5 WHERE id = ?`, e1); err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	r.code, r.got = 200, nil
	r.mu.Unlock()
	r.clk.Advance(time.Hour)
	r.e.Deliver(r.ctx)
	got := r.digestsGot()
	if len(got) != 1 || got[0].Total != 2 || got[0].Digest.Ended != 1 {
		t.Fatalf("digests: %+v", got)
	}
	// The list stays with the engine: what a channel receives is the entries of Top.
	if len(got[0].Digest.List) != 0 || len(got[0].Digest.Top) != 2 {
		t.Fatalf("list %d, top %d", len(got[0].Digest.List), len(got[0].Digest.Top))
	}
	for _, a := range got[0].Digest.Top {
		if a.Ended != (a.Episode == e1) {
			t.Fatalf("%s told over=%v", a.ID, a.Ended)
		}
	}
}
