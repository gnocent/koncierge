package alerts

import (
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// journal lists the phases the export would read, as "id:phase".
func (r *rig) journal() string {
	r.t.Helper()
	rows, err := r.st.AlertEventsAfter(r.ctx, 0, 100)
	if err != nil {
		r.t.Fatal(err)
	}
	var out []string
	for _, row := range rows {
		var n Notification
		if err := json.Unmarshal(row.Payload, &n); err != nil {
			r.t.Fatalf("payload: %v", err)
		}
		if n.Cluster != row.Cluster || n.At != row.Ts {
			r.t.Errorf("row %+v does not say what its payload says", row)
		}
		out = append(out, n.ID+":"+n.Phase)
	}
	return strings.Join(out, " ")
}

// The phases of an alert reach the export with no channel configured, when and
// as they would have rung: after the minimal duration, not for what is excluded
// or silenced, and the end as late as the start.
func TestPhasesAreJournaledWithoutAChannel(t *testing.T) {
	r := newRig(t)
	r.cfg.Webhook = config.AlertWebhook{}
	r.e = New(r.cfg, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if len(r.e.Channels()) != 0 {
		t.Fatalf("channels: %v", r.e.Channels())
	}
	short := diag.Issue{ID: "offline", Kind: diag.KindOffline, Severity: diag.Severe, Total: 1}
	excluded := diag.Issue{ID: "no_reader", Kind: "no_reader", Severity: diag.Warn, Total: 1}
	silenced := diag.Issue{ID: "machine_lost:kafka-c", Kind: diag.KindMachineLost, Severity: diag.Severe, Subject: "kafka-c", Total: 1}
	until := r.clk.Now().Add(time.Hour).UnixMilli()
	if _, err := r.st.AddSilence(r.ctx, store.Silence{Cluster: "c", Object: "kafka-c", Until: until, Author: "me"}); err != nil {
		t.Fatal(err)
	}

	r.tick(lost, short, excluded, silenced)
	r.clk.Advance(time.Minute)
	r.tick(lost, excluded, silenced) // the short one is gone before its time
	if got := r.journal(); got != "" {
		t.Fatalf("before the minimal duration: %s", got)
	}
	r.clk.Advance(2 * time.Minute)
	r.tick(lost, excluded, silenced)
	r.clk.Advance(time.Minute)
	r.tick(lost, excluded, silenced)
	if got := r.journal(); got != "machine_lost:kafka-b:start" {
		t.Fatalf("started: %s", got)
	}
	r.clk.Advance(time.Minute)
	r.tick(excluded, silenced)
	r.clk.Advance(3 * time.Minute)
	r.tick(excluded, silenced)
	if got := r.journal(); got != "machine_lost:kafka-b:start machine_lost:kafka-b:end" {
		t.Fatalf("ended: %s", got)
	}
	// The phase says what a channel would have been told.
	rows, _ := r.st.AlertEventsAfter(r.ctx, 0, 10)
	var start Notification
	json.Unmarshal(rows[0].Payload, &start)
	if start.Severity != diag.Severe || start.Subject != "kafka-b" || start.Total != 1 || start.Text() == "" {
		t.Errorf("start: %+v", start)
	}
	if left, _ := r.st.Due(r.ctx, r.clk.Now().Add(time.Hour).UnixMilli(), 10); len(left) != 0 {
		t.Errorf("%d notifications queued with no channel", len(left))
	}
}

// With a channel, the journal and the notifications say the same, and keep saying
// it once the outbox has forgotten what it sent.
func TestJournalFollowsTheChannels(t *testing.T) {
	r := newRig(t)
	r.tick(lost)
	r.clk.Advance(3 * time.Minute)
	r.tick(lost)
	r.clk.Advance(time.Minute)
	r.tick()
	r.clk.Advance(3 * time.Minute)
	r.tick()
	want := "machine_lost:kafka-b:start machine_lost:kafka-b:end"
	if got := r.phases(); got != want {
		t.Fatalf("sent: %s", got)
	}
	if got := r.journal(); got != want {
		t.Errorf("journal: %s, sent %s", got, want)
	}
	if due, _ := r.st.Due(r.ctx, r.clk.Now().Add(24*time.Hour).UnixMilli(), 10); len(due) != 0 {
		t.Errorf("still waiting: %+v", due)
	}
}
