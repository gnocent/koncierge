package alerts

import (
	"strings"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/diag"
)

var warned = diag.Issue{ID: "disk_x", Kind: "disk_saturation", Severity: diag.Warn, Subject: "d", Total: 1}

func (r *rig) setNotify(n config.AlertNotify) { r.e.SetNotify(n) }

// A channel set to hear "severe" does not hear a warning, hears it once it gets worse, and hears the end of
// what it heard (and not the end of what it never did).
func TestMinSeverity(t *testing.T) {
	r := newRig(t)
	r.setNotify(config.AlertNotify{Channels: []config.NotifyChannel{{Channel: "webhook", MinSeverity: "severe"}}})
	r.tick(warned)
	r.clk.Advance(3 * time.Minute)
	r.tick(warned)
	if got := r.phases(); got != "" {
		t.Fatalf("a warning under a channel for severe: %s", got)
	}
	// It gets worse: told again, as a start, at the new severity.
	worse := warned
	worse.Severity = diag.Severe
	r.clk.Advance(30 * time.Second)
	r.tick(worse)
	r.clk.Advance(3 * time.Minute)
	r.tick(worse)
	if got := r.phases(); got != "disk_x:start" {
		t.Fatalf("worse: %s", got)
	}
	// It goes down to a warning, then goes: the end is told (it was told as severe).
	r.clk.Advance(30 * time.Second)
	r.tick(warned)
	r.clk.Advance(30 * time.Second)
	r.tick()
	r.clk.Advance(3 * time.Minute)
	r.tick()
	r.clk.Advance(3 * time.Minute)
	r.tick()
	if got := r.phases(); got != "disk_x:start disk_x:end" {
		t.Fatalf("the end of what was heard: %s", got)
	}
}

// What was only a warning has no end for a channel for severe, and everything goes where nothing is set.
func TestMinSeverityKeepsTheEndOfAWarningAway(t *testing.T) {
	r := newRig(t)
	r.setNotify(config.AlertNotify{Channels: []config.NotifyChannel{{Channel: "webhook", MinSeverity: "severe"}}})
	r.tick(warned)
	r.clk.Advance(3 * time.Minute)
	r.tick(warned)
	r.tick()
	r.clk.Advance(3 * time.Minute)
	r.tick()
	r.clk.Advance(3 * time.Minute)
	r.tick()
	if got := r.phases(); got != "" {
		t.Errorf("a warning came and went: %s", got)
	}
	r2 := newRig(t) // no setting: every severity
	r2.tick(warned)
	r2.clk.Advance(3 * time.Minute)
	r2.tick(warned)
	if got := r2.phases(); got != "disk_x:start" {
		t.Errorf("no setting: %s", got)
	}
}

// With a public address the messages carry a link on the page of the episode; without, none.
func TestLink(t *testing.T) {
	r := newRig(t)
	r.tick(lost)
	r.clk.Advance(3 * time.Minute)
	r.tick(lost)
	if r.got[0].Link != "" {
		t.Errorf("a link without a public address: %q", r.got[0].Link)
	}
	r.setNotify(config.AlertNotify{PublicURL: "https://k.example.local/"})
	r.clk.Advance(30 * time.Second)
	r.tick()
	r.clk.Advance(3 * time.Minute)
	r.tick()
	r.clk.Advance(3 * time.Minute)
	r.tick()
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.got) != 2 {
		t.Fatalf("%d messages", len(r.got))
	}
	end := r.got[1]
	if end.Episode == 0 || end.Link != "https://k.example.local/c/c/alerts?a="+itoa(end.Episode) {
		t.Errorf("link of the end: %q (episode %d)", end.Link, end.Episode)
	}
	if !strings.HasSuffix(end.Text(), end.Link) {
		t.Errorf("the text ends with the link: %q", end.Text())
	}
	if m := string(message("a@x", []string{"b@x"}, end)); !strings.HasSuffix(m, end.Link+"\r\n") {
		t.Errorf("the last line of the mail: %q", m)
	}
}

func itoa(n int64) string {
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

// The link of an event rule is the events page of its cluster.
func TestLinkOfAnEvent(t *testing.T) {
	r := newRig(t)
	r.setNotify(config.AlertNotify{PublicURL: "https://k.example.local"})
	if got := r.e.linkOf(Notification{Cluster: "prod eu", Phase: PhaseEvent}); got != "https://k.example.local/c/prod%20eu/events" {
		t.Errorf("%q", got)
	}
	if got := r.e.linkOf(Notification{Cluster: "c", Phase: PhaseStart}); got != "https://k.example.local/c/c/alerts" {
		t.Errorf("no episode: %q", got)
	}
}

// The least severity of a channel holds back what is an alert, a problem and the notification of an event
// rule alike; a request of approval and its decision are no severity, and always arrive.
func TestMinSeverityHoldsEventsAndNotApprovals(t *testing.T) {
	r := newRig(t)
	r.setNotify(config.AlertNotify{Channels: []config.NotifyChannel{{Channel: "webhook", MinSeverity: "severe"}}})
	soft := config.EventRule{Name: "soft", Types: []string{"acl_added"}, Severity: "warn"}
	hard := config.EventRule{Name: "hard", Types: []string{"topic_deleted"}, Severity: "severe"}
	if !r.notify("c", soft, journalEvent("acl_added", "User:a", at14(2, 0), "")) {
		t.Fatal("not queued") // queued: the batch is recorded, no channel is told
	}
	r.notify("c", hard, journalEvent("topic_deleted", "prod.a", at14(2, 1), ""))
	for _, st := range []string{ApprovalAsked, ApprovalExecuted} {
		r.e.NotifyApproval(r.ctx, "c", ApprovalInfo{ID: 7, State: st, Kind: "topic.delete", Target: "prod.a", Author: "ann", DecidedBy: "bob"}, "topic")
	}
	r.e.Deliver(r.ctx)
	if got := r.phases(); got != "event:hard:event approval:7:approval approval:7:approval" {
		t.Fatalf("received: %q", got)
	}
}

// A channel hears the end of an alert only if the worst severity already told passes its least severity: a
// severity that the alert reached since, and that no message told, does not give a channel for severe an end
// without a start.
func TestAnEndIsNotToldToAChannelThatHeardNoStart(t *testing.T) {
	r := newRig(t)
	r.setNotify(config.AlertNotify{Channels: []config.NotifyChannel{{Channel: "webhook", MinSeverity: "severe"}}})
	r.tick(warned)
	r.clk.Advance(3 * time.Minute)
	r.tick(warned) // the start, as a warning: the channel for severe does not hear it
	worse := warned
	worse.Severity = diag.Severe
	r.clk.Advance(30 * time.Second)
	r.tick(worse) // severe, but not for long enough to be told
	r.clk.Advance(30 * time.Second)
	r.tick()
	r.clk.Advance(3 * time.Minute)
	r.tick()
	r.clk.Advance(3 * time.Minute)
	r.tick()
	if got := r.phases(); got != "" {
		t.Fatalf("the end of what the channel never heard: %s", got)
	}
	if eps := r.episodes("closed"); len(eps) != 1 {
		t.Fatalf("the alert did end: %+v", eps)
	}
}
