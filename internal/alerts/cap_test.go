package alerts

import (
	"encoding/json"
	"testing"
	"time"

	"koncierge/internal/config"
)

// capRig sets the webhook channel to a cap by hour.
func (r *rig) capRig(perHour int) {
	r.setNotify(config.AlertNotify{Channels: []config.NotifyChannel{{Channel: "webhook", MaxPerHour: perHour}}})
}

// queue puts a message in the queue of the webhook channel, due now.
func (r *rig) queue(phase, severity, id string, episode int64) {
	r.t.Helper()
	b, err := json.Marshal(Notification{Cluster: "c", ID: id, Kind: "k", Severity: severity, Phase: phase, Episode: episode, At: r.clk.Now().UnixMilli()})
	if err != nil {
		r.t.Fatal(err)
	}
	if err := r.st.Enqueue(r.ctx, []string{"webhook"}, b, r.clk.Now().UnixMilli()); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) sentCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.got)
}

// Past N messages in the hour, the next ones wait in the queue, not tried, until the end of the hour; then they go.
func TestCapKeepsWhatPassesNInTheHour(t *testing.T) {
	r := newRig(t)
	r.capRig(2)
	for _, id := range []string{"a", "b", "c"} {
		r.queue(PhaseStart, "warn", id, 0)
	}
	r.e.Deliver(r.ctx)
	if got := r.sentCount(); got != 2 {
		t.Fatalf("sent %d, want 2", got)
	}
	n, until, err := r.st.Capped(r.ctx, "webhook")
	if err != nil || n != 1 || until != time.Date(2026, 11, 1, 13, 0, 0, 0, time.UTC).UnixMilli() {
		t.Fatalf("kept: %d until %d %v", n, until, err)
	}
	r.e.Deliver(r.ctx)
	if got := r.sentCount(); got != 2 {
		t.Fatalf("sent again in the same hour: %d", got)
	}
	r.clk.Advance(time.Hour)
	r.e.Deliver(r.ctx)
	if got := r.sentCount(); got != 3 {
		t.Fatalf("what was kept does not go at the next hour: %d", got)
	}
	if n, _, _ := r.st.Capped(r.ctx, "webhook"); n != 0 {
		t.Fatalf("still kept once sent: %d", n)
	}
}

// Without a cap, nothing changes.
func TestNoCapSendsEverything(t *testing.T) {
	r := newRig(t)
	r.capRig(0)
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		r.queue(PhaseStart, "warn", id, 0)
	}
	r.e.Deliver(r.ctx)
	if got := r.sentCount(); got != 5 {
		t.Fatalf("sent %d, want 5", got)
	}
	if n, _, _ := r.st.Capped(r.ctx, "webhook"); n != 0 {
		t.Fatalf("kept %d with no cap", n)
	}
}

func everyCapped(d time.Duration, perHour int) config.AlertNotify {
	return config.AlertNotify{Channels: []config.NotifyChannel{{Channel: "webhook", Reminder: config.Delay(d), MaxPerHour: perHour}}}
}
