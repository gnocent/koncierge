package alerts

import (
	"testing"
	"time"

	"koncierge/internal/diag"
)

var crossed = diag.Issue{ID: "rule_crossed:network-threads-busy", Kind: diag.KindRuleCrossed, Severity: diag.Warn, Subject: "network-threads-busy", Total: 1,
	Items: []diag.Item{{Name: "1"}}}

// A threshold of the operators has its own duration, both ways: the minimal duration of the
// alerts, which the other problems wait for, would be added to it.
func TestARuleCrossedIsNotHeldBackByTheMinimalDuration(t *testing.T) {
	r := newRig(t)
	r.tick(crossed, lost)
	if got := r.phases(); got != "rule_crossed:network-threads-busy:start" {
		t.Fatalf("the rule is told at once, the lost machine waits: %s", got)
	}
	r.clk.Advance(30 * time.Second)
	r.tick(crossed, lost)
	if got := r.phases(); got != "rule_crossed:network-threads-busy:start" {
		t.Fatalf("told once: %s", got)
	}
	// The rule stops holding: its end is told at the next reading, the machine's alert is not
	// over for the minimal duration that follows its own end.
	r.clk.Advance(30 * time.Second)
	r.tick(lost)
	if got := r.phases(); got != "rule_crossed:network-threads-busy:start rule_crossed:network-threads-busy:end" {
		t.Fatalf("the end of the rule: %s", got)
	}
	if left, _ := r.st.Alerts(r.ctx, "c"); len(left) != 1 || left[0].Kind != diag.KindMachineLost {
		t.Errorf("left: %+v", left)
	}
}

// A new object that crosses the rule is told at once too: it waited its own duration already.
func TestAnObjectThatEntersARuleCrossedIsToldAtOnce(t *testing.T) {
	r := newRig(t)
	r.tick(crossed)
	more := crossed
	more.Total, more.Items = 2, []diag.Item{{Name: "1"}, {Name: "2"}}
	r.clk.Advance(30 * time.Second)
	r.tick(more)
	if got := r.phases(); got != "rule_crossed:network-threads-busy:start rule_crossed:network-threads-busy:start" {
		t.Fatalf("%s", got)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if n := r.got[1]; n.Total != 2 || n.Subject != "network-threads-busy" || n.Kind != "rule_crossed" {
		t.Errorf("%+v", n)
	}
}

// What is not complete leaves the alert as it is, for a rule as for the others.
func TestARuleCrossedIsNotOverWhenNothingIsKnown(t *testing.T) {
	r := newRig(t)
	r.tick(crossed)
	r.clk.Advance(time.Minute)
	if err := r.e.Observe(r.ctx, "c", nil, false); err != nil {
		t.Fatal(err)
	}
	r.e.Deliver(r.ctx)
	if got := r.phases(); got != "rule_crossed:network-threads-busy:start" {
		t.Errorf("%s", got)
	}
}

// Notified gives the alerts of a kind whose start was sent, which a restart reads back: not those
// still waiting for their duration, not those of another kind.
func TestNotifiedGivesTheAlertsToldAndOfTheKind(t *testing.T) {
	r := newRig(t)
	r.tick(crossed, lost)
	got, err := r.e.Notified(r.ctx, "c", diag.KindRuleCrossed)
	if err != nil || len(got) != 1 || got[0].ID != crossed.ID || len(got[0].Items) != 1 || got[0].Items[0] != "1" {
		t.Fatalf("%+v %v", got, err)
	}
	if got, _ := r.e.Notified(r.ctx, "c", diag.KindMachineLost); len(got) != 0 {
		t.Errorf("the lost machine still waits for its duration: %+v", got)
	}
}
