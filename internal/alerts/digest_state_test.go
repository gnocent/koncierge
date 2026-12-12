package alerts

import (
	"testing"
	"time"

	"koncierge/internal/config"
)

// A state that cannot be read puts the digest off: it is not made without what it needs to say (the linked alerts),
// its lines stay in the queue, and it goes once the state is readable again.
func TestDigestIsPutOffWhenTheStateCannotBeRead(t *testing.T) {
	r := newRig(t)
	r.capRig(1)
	r.queueIn("c1", PhaseStart, "warn", "a1", 1)
	r.queueIn("c1", PhaseStart, "warn", "a2", 2)
	r.queueIn("c1", PhaseStart, "warn", "a3", 3)
	r.e.Deliver(r.ctx)
	r.clk.Advance(time.Hour)
	if _, err := r.st.Meta.ExecContext(r.ctx, `ALTER TABLE alert RENAME TO alert_away`); err != nil {
		t.Fatal(err)
	}
	r.e.Deliver(r.ctx)
	// No digest is made; nothing is lost and nothing leaves alone: the first went in its hour, the two kept lines wait for the digest.
	if d, o := r.outboxPhases(); d != 0 || o != 2 || r.sentCount() != 1 || len(r.digestsGot()) != 0 {
		t.Fatalf("state unreadable: %d digests, %d lines, %d received", d, o, r.sentCount())
	}
	if _, err := r.st.Meta.ExecContext(r.ctx, `ALTER TABLE alert_away RENAME TO alert`); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Hour)
	r.e.Deliver(r.ctx)
	r.e.Deliver(r.ctx)
	told := 0
	for _, n := range r.digestsGot() {
		told += n.Total
	}
	if got := r.sentCount() - len(r.digestsGot()); told != 3-got {
		t.Fatalf("told %d in digests, %d alone: three were queued", told, got)
	}
	if len(r.digestsGot()) != 1 {
		t.Fatalf("digests: %+v", r.digestsGot())
	}
}

// The digest carries the link of the page of its cluster's alerts when the public address is set, none when it is not.
func TestDigestCarriesTheLink(t *testing.T) {
	for _, tc := range []struct{ base, want string }{
		{"https://k.example.local/", "https://k.example.local/c/c1/alerts"},
		{"", ""},
	} {
		r := newRig(t)
		r.setNotify(config.AlertNotify{PublicURL: tc.base, Channels: []config.NotifyChannel{{Channel: "webhook", MaxPerHour: 1}}})
		r.queueIn("c1", PhaseStart, "warn", "a1", 1)
		r.queueIn("c1", PhaseStart, "warn", "a2", 2)
		r.e.Deliver(r.ctx)
		r.clk.Advance(time.Hour)
		r.e.Deliver(r.ctx)
		got := r.digestsGot()
		if len(got) != 1 || got[0].Link != tc.want {
			t.Errorf("base %q: %+v", tc.base, got)
		}
	}
}
