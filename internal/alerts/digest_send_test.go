package alerts

import (
	"encoding/json"
	"testing"
	"time"
)

// queueIn is queue for a cluster.
func (r *rig) queueIn(cluster, phase, severity, id string, episode int64) {
	r.t.Helper()
	b, err := json.Marshal(Notification{Cluster: cluster, ID: id, Kind: "k", Severity: severity, Phase: phase, Episode: episode, At: r.clk.Now().UnixMilli()})
	if err != nil {
		r.t.Fatal(err)
	}
	if err := r.st.Enqueue(r.ctx, []string{"webhook"}, b, r.clk.Now().UnixMilli()); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) outboxPhases() (digests, others int) {
	r.t.Helper()
	rows, err := r.st.Meta.QueryContext(r.ctx, `SELECT json_extract(payload, '$.phase') FROM alert_outbox`)
	if err != nil {
		r.t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		rows.Scan(&p)
		if p == PhaseDigest {
			digests++
		} else {
			others++
		}
	}
	return
}

func (r *rig) digestsGot() (out []Notification) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, n := range r.got {
		if n.Phase == PhaseDigest {
			out = append(out, n)
		}
	}
	return
}

// At the end of the hour, a channel sends one digest for each cluster, and what they took is gone from the queue.
func TestDigestIsOnePerClusterAtTheEndOfTheHour(t *testing.T) {
	r := newRig(t)
	r.capRig(1)
	r.queueIn("c1", PhaseStart, "warn", "a1", 1) // the one message of the hour
	r.queueIn("c1", PhaseStart, "warn", "a2", 2)
	r.queueIn("c1", PhaseStart, "warn", "a3", 3)
	r.queueIn("c2", PhaseStart, "warn", "b1", 4)
	r.e.Deliver(r.ctx)
	if d, o := r.outboxPhases(); d != 0 || o != 3 {
		t.Fatalf("before the end of the hour: %d digests, %d others", d, o)
	}
	r.clk.Advance(time.Hour)
	r.e.Deliver(r.ctx)
	got := r.digestsGot()
	if len(got) != 2 || got[0].Cluster != "c1" || got[1].Cluster != "c2" {
		t.Fatalf("digests: %+v", got)
	}
	if got[0].Total != 2 || got[1].Total != 1 {
		t.Fatalf("a digest says nothing of another cluster: %d, %d", got[0].Total, got[1].Total)
	}
	if d, o := r.outboxPhases(); d != 0 || o != 0 {
		t.Fatalf("queue: %d digests, %d others", d, o)
	}
	// The hour of the first messages holds the one that the cap let through; the digests, sent in the next
	// hour, do not count.
	if n, err := r.st.SentInHour(r.ctx, "webhook", time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC).UnixMilli()); err != nil || n != 1 {
		t.Fatalf("the messages of the hour: %d %v", n, err)
	}
	if n, err := r.st.SentInHour(r.ctx, "webhook", time.Date(2026, 11, 1, 13, 0, 0, 0, time.UTC).UnixMilli()); err != nil || n != 0 {
		t.Fatalf("a digest does not count: %d %v", n, err)
	}
}

// A channel down at the end of the hour: one digest in the queue, tried again, never two; what it told is not
// lost and goes once when the channel is back.
func TestDigestOfAChannelDownIsOneAndGoesOnce(t *testing.T) {
	r := newRig(t)
	r.capRig(1)
	r.queueIn("c1", PhaseStart, "warn", "a1", 1)
	r.queueIn("c1", PhaseStart, "warn", "a2", 2)
	r.e.Deliver(r.ctx)
	r.clk.Advance(time.Hour)
	r.mu.Lock()
	r.code = 500
	r.mu.Unlock()
	for i := 0; i < 3; i++ {
		r.e.Deliver(r.ctx)
		if d, o := r.outboxPhases(); d != 1 || o != 0 {
			t.Fatalf("try %d: %d digests, %d others in the queue", i, d, o)
		}
		r.clk.Advance(10 * time.Minute)
	}
	r.mu.Lock()
	r.code = 200
	r.got = nil
	r.mu.Unlock()
	r.clk.Advance(time.Hour)
	r.e.Deliver(r.ctx)
	r.e.Deliver(r.ctx)
	if got := r.digestsGot(); len(got) != 1 || got[0].Total != 1 {
		t.Fatalf("digests received: %+v", got)
	}
	if d, o := r.outboxPhases(); d != 0 || o != 0 {
		t.Fatalf("queue: %d, %d", d, o)
	}
}

// The cap lifted in the hour: the next messages go, what was kept waits for the end of the hour.
func TestDigestAfterTheCapIsLiftedInTheHour(t *testing.T) {
	r := newRig(t)
	r.capRig(1)
	r.queueIn("c1", PhaseStart, "warn", "a1", 1)
	r.queueIn("c1", PhaseStart, "warn", "a2", 2)
	r.e.Deliver(r.ctx)
	r.capRig(0)
	r.queueIn("c1", PhaseStart, "warn", "a3", 3)
	r.e.Deliver(r.ctx)
	if got := r.sentCount(); got != 2 {
		t.Fatalf("sent %d, want 2 (a3 goes, a2 waits)", got)
	}
	r.clk.Advance(time.Hour)
	r.e.Deliver(r.ctx)
	if got := r.digestsGot(); len(got) != 1 || got[0].Total != 1 || got[0].Digest.Top[0].ID != "a2" {
		t.Fatalf("digests: %+v", got)
	}
}
