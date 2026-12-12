package alerts

import (
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/store"
)

func every(d time.Duration) config.AlertNotify {
	return config.AlertNotify{Channels: []config.NotifyChannel{{Channel: "webhook", Reminder: config.Delay(d)}}}
}

// remind looks at the reminders and sends what is due.
func (r *rig) remind() {
	r.t.Helper()
	r.e.Remind(r.ctx)
	r.e.Deliver(r.ctx)
}

func (r *rig) count(phase string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, g := range r.got {
		if g.Phase == phase {
			n++
		}
	}
	return n
}

// opened makes the alert last and be told: the start is sent.
func (r *rig) opened(issues ...diag.Issue) int64 {
	r.t.Helper()
	r.tick(issues...)
	r.clk.Advance(3 * time.Minute)
	r.tick(issues...)
	eps := r.episodes("open")
	if len(eps) == 0 || r.count(PhaseStart) == 0 {
		r.t.Fatalf("not opened: %+v", eps)
	}
	return eps[0].ID
}

// The reminder goes on after a view, and stops when the alert is taken: the criterion of the frame.
func TestRemindContinuesAfterAViewAndStopsWhenTaken(t *testing.T) {
	r := newRig(t)
	r.setNotify(every(15 * time.Minute))
	id := r.opened(lost)
	r.remind()
	if r.count(PhaseReminder) != 0 {
		t.Fatal("a reminder before the interval")
	}
	r.clk.Advance(16 * time.Minute)
	r.tick(lost)
	r.remind()
	if r.count(PhaseReminder) != 1 {
		t.Fatalf("first reminder: %s", r.phases())
	}
	// Seen is not taken: the next one comes, from the date of the last send.
	if _, err := r.st.MarkSeen(r.ctx, id, "ann", r.clk.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(10 * time.Minute)
	r.tick(lost)
	r.remind()
	if r.count(PhaseReminder) != 1 {
		t.Fatalf("a reminder before the interval since the last one: %s", r.phases())
	}
	r.clk.Advance(6 * time.Minute)
	r.tick(lost)
	r.remind()
	if r.count(PhaseReminder) != 2 {
		t.Fatalf("after a view the reminders go on: %s", r.phases())
	}
	ds, _ := r.st.Deliveries(r.ctx, []int64{id})
	if ds[id][0].Reminders != 2 {
		t.Errorf("count of the reminders: %+v", ds[id])
	}
	// Taken: no more.
	if _, err := r.st.TakeEpisodes(r.ctx, "c", []int64{id}, "ann", "on it", r.clk.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		r.clk.Advance(20 * time.Minute)
		r.tick(lost)
		r.remind()
	}
	if r.count(PhaseReminder) != 2 {
		t.Errorf("a reminder for an alert that is taken: %s", r.phases())
	}
}

// A reminder waiting behind a channel that is down does not leave for an alert taken meanwhile.
func TestARemindersQueuedBehindADownChannelDoesNotLeaveOnceTaken(t *testing.T) {
	r := newRig(t)
	r.setNotify(every(15 * time.Minute))
	id := r.opened(lost)
	r.code = 500
	r.clk.Advance(16 * time.Minute)
	r.tick(lost)
	r.remind() // queued, fails
	if r.count(PhaseReminder) != 0 {
		t.Fatal("sent by a channel that is down")
	}
	if n := outbox(t, r, "reminder"); n != 1 {
		t.Fatalf("the reminder waits: %d", n)
	}
	if _, err := r.st.TakeEpisodes(r.ctx, "c", []int64{id}, "ann", "on it", r.clk.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	r.code = 200
	r.clk.Advance(3 * time.Hour)
	r.tick(lost)
	r.remind()
	if r.count(PhaseReminder) != 0 || outbox(t, r, "reminder") != 0 {
		t.Errorf("the reminder left, or stays: %s, %d waiting", r.phases(), outbox(t, r, "reminder"))
	}
}

func outbox(t *testing.T, r *rig, phase string) int {
	t.Helper()
	var n int
	if err := r.st.Meta.QueryRowContext(r.ctx, `SELECT count(*) FROM alert_outbox WHERE json_extract(payload, '$.phase') = ?`, phase).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Forty alerts: one message for the channel and the cluster, that lists them.
func TestRemindersAreGroupedByChannelAndCluster(t *testing.T) {
	r := newRig(t)
	r.setNotify(every(15 * time.Minute))
	var issues []diag.Issue
	for i := range 40 {
		issues = append(issues, diag.Issue{ID: fmt.Sprintf("machine_lost:k%d", i), Kind: diag.KindMachineLost, Severity: diag.Severe, Subject: fmt.Sprintf("k%d", i), Total: 1})
	}
	r.opened(issues...)
	if got := r.count(PhaseStart); got != 40 {
		t.Fatalf("%d starts", got)
	}
	r.clk.Advance(16 * time.Minute)
	r.tick(issues...)
	r.remind()
	r.remind()
	if r.count(PhaseReminder) != 1 {
		t.Fatalf("%d reminders", r.count(PhaseReminder))
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, g := range r.got {
		if g.Phase == PhaseReminder && (len(g.Alerts) != 40 || g.Total != 40 || g.Severity != diag.Severe) {
			t.Errorf("the message: %d alerts, total %d, %s", len(g.Alerts), g.Total, g.Severity)
		}
	}
}

// No interval: no reminder, whatever the time. A restart queues no second message.
func TestNoIntervalNoReminderAndARestartDoesNotDouble(t *testing.T) {
	r := newRig(t)
	r.opened(lost)
	r.clk.Advance(48 * time.Hour)
	r.tick(lost)
	r.remind()
	if r.count(PhaseReminder) != 0 {
		t.Fatalf("a reminder with no interval: %s", r.phases())
	}
	r.setNotify(every(15 * time.Minute))
	r.e.Remind(r.ctx) // queued, not sent yet
	r.e.Remind(r.ctx)
	again := New(config.Alerts{Webhook: r.cfg.Webhook, MinDuration: r.cfg.MinDuration, Notify: every(15 * time.Minute)}, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	again.Remind(r.ctx) // a restart
	if n := outbox(t, r, "reminder"); n != 1 {
		t.Fatalf("%d reminders waiting", n)
	}
	r.e.Deliver(r.ctx)
	if r.count(PhaseReminder) != 1 {
		t.Errorf("%s", r.phases())
	}
}

// A silence, or the end, between the queue and the send leaves the alert out; with none left nothing leaves.
func TestAReminderLeavesOutWhatIsSilencedOrOver(t *testing.T) {
	r := newRig(t)
	r.setNotify(every(15 * time.Minute))
	other := diag.Issue{ID: "machine_lost:kafka-c", Kind: diag.KindMachineLost, Severity: diag.Warn, Subject: "kafka-c", Total: 1}
	r.opened(lost, other)
	r.clk.Advance(16 * time.Minute)
	r.tick(lost, other)
	r.e.Remind(r.ctx)
	if _, err := r.st.AddSilence(r.ctx, store.Silence{Cluster: "c", Object: "kafka-b", Until: r.clk.Now().Add(time.Hour).UnixMilli(), Author: "x"}); err != nil {
		t.Fatal(err)
	}
	r.e.Deliver(r.ctx)
	r.mu.Lock()
	var got []ReminderAlert
	for _, g := range r.got {
		if g.Phase == PhaseReminder {
			got = g.Alerts
		}
	}
	r.mu.Unlock()
	if len(got) != 1 || got[0].ID != other.ID {
		t.Fatalf("the silenced one is out: %+v", got)
	}
}

// A silence stops the reminders of what it covers.
func TestNoReminderUnderASilence(t *testing.T) {
	r := newRig(t)
	r.setNotify(every(15 * time.Minute))
	r.opened(lost)
	if _, err := r.st.AddSilence(r.ctx, store.Silence{Cluster: "c", Until: r.clk.Now().Add(5 * time.Hour).UnixMilli(), Author: "x"}); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Hour)
	r.tick(lost)
	r.remind()
	if r.count(PhaseReminder) != 0 || outbox(t, r, "reminder") != 0 {
		t.Errorf("reminded under a silence: %s", r.phases())
	}
}

// What the channel did not receive (it was under its least severity) is not reminded.
func TestNoReminderForWhatTheChannelNeverReceived(t *testing.T) {
	r := newRig(t)
	r.setNotify(config.AlertNotify{Channels: []config.NotifyChannel{{Channel: "webhook", MinSeverity: "severe", Reminder: config.Delay(15 * time.Minute)}}})
	warn := diag.Issue{ID: "disk_x", Kind: "disk_saturation", Severity: diag.Warn, Subject: "d", Total: 1}
	r.tick(warn)
	r.clk.Advance(3 * time.Minute)
	r.tick(warn)
	r.clk.Advance(time.Hour)
	r.tick(warn)
	r.remind()
	if r.phases() != "" || outbox(t, r, "reminder") != 0 {
		t.Errorf("a reminder for what the channel never heard: %s", r.phases())
	}
}

// A reminder given up at the send (the alert was taken meanwhile) leaves no failure on the channel: the band
// "channel failing, 0 alerts not received" is not left on the page. The alerts that remain keep none of
// that reminder's failure either when it leaves without the one that was taken.
func TestAGivenUpReminderClearsItsFailure(t *testing.T) {
	r := newRig(t)
	r.setNotify(every(15 * time.Minute))
	other := diag.Issue{ID: "machine_lost:kafka-c", Kind: diag.KindMachineLost, Severity: diag.Severe, Subject: "kafka-c", Total: 1}
	r.tick(lost, other)
	r.clk.Advance(3 * time.Minute)
	r.tick(lost, other)
	var ids []int64
	for _, ep := range r.episodes("open") {
		ids = append(ids, ep.ID)
	}
	if len(ids) != 2 {
		t.Fatalf("episodes: %v", ids)
	}
	r.code = 500
	r.clk.Advance(16 * time.Minute)
	r.tick(lost, other)
	r.remind() // queued, fails: both episodes carry the failure
	states, err := r.st.ChannelStates(r.ctx, nil)
	if err != nil || states["webhook"].FailingSince == 0 {
		t.Fatalf("the failure is marked: %+v, %v", states, err)
	}
	// One is taken, the channel comes back: the reminder leaves with the other, and the one taken is clean.
	if _, err := r.st.TakeEpisodes(r.ctx, "c", ids[:1], "ann", "on it", r.clk.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	r.code = 200
	r.clk.Advance(3 * time.Hour)
	r.tick(lost, other)
	r.e.Deliver(r.ctx)
	ds, _ := r.st.Deliveries(r.ctx, ids)
	if ds[ids[0]][0].ErrorClass != "" || ds[ids[1]][0].ErrorClass != "" {
		t.Errorf("failures left: %+v", ds)
	}
	// The other is taken too while the channel is down again: the reminder is given up, no failure stays.
	r.code = 500
	r.clk.Advance(16 * time.Minute)
	r.tick(lost, other)
	r.remind()
	if states, _ := r.st.ChannelStates(r.ctx, nil); states["webhook"].FailingSince == 0 {
		t.Fatalf("the failure is marked again: %+v", states)
	}
	if _, err := r.st.TakeEpisodes(r.ctx, "c", ids[1:], "bob", "on it", r.clk.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(3 * time.Hour)
	r.tick(lost, other)
	r.e.Deliver(r.ctx)
	if states, _ := r.st.ChannelStates(r.ctx, nil); len(states) != 0 {
		t.Errorf("a channel failing for no alert: %+v", states)
	}
	if outbox(t, r, "reminder") != 0 {
		t.Errorf("the reminder stays queued")
	}
}

// A reminder whose state cannot be read when it leaves does not leave: it is tried again later, and goes
// then, on what is true by then.
func TestAReminderWhoseStateCannotBeReadWaits(t *testing.T) {
	r := newRig(t)
	r.setNotify(every(15 * time.Minute))
	r.opened(lost)
	r.clk.Advance(16 * time.Minute)
	r.tick(lost)
	r.e.Remind(r.ctx) // queued, not yet sent
	if outbox(t, r, "reminder") != 1 {
		t.Fatal("not queued")
	}
	if _, err := r.st.Meta.ExecContext(r.ctx, `ALTER TABLE alert_delivery RENAME TO alert_delivery_off`); err != nil {
		t.Fatal(err)
	}
	r.e.Deliver(r.ctx)
	if r.count(PhaseReminder) != 0 || outbox(t, r, "reminder") != 1 {
		t.Fatalf("sent on a state that was not read: %s, %d waiting", r.phases(), outbox(t, r, "reminder"))
	}
	if _, err := r.st.Meta.ExecContext(r.ctx, `ALTER TABLE alert_delivery_off RENAME TO alert_delivery`); err != nil {
		t.Fatal(err)
	}
	r.e.Deliver(r.ctx)
	if r.count(PhaseReminder) != 0 {
		t.Fatalf("tried again at once: %s", r.phases())
	}
	r.clk.Advance(time.Minute)
	r.e.Deliver(r.ctx)
	if r.count(PhaseReminder) != 1 || outbox(t, r, "reminder") != 0 {
		t.Fatalf("not sent once the state is read: %s, %d waiting", r.phases(), outbox(t, r, "reminder"))
	}
}
