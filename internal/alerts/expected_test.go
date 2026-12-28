package alerts

import (
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/store"
)

var other = diag.Issue{ID: "broker_lost:9", Kind: diag.KindBrokerLost, Severity: diag.Severe, Subject: "9", Total: 1}

func expecting(ids ...string) ExpectedFunc {
	return func(_ string, iss *diag.Issue) (Expectation, bool) {
		for _, id := range ids {
			if iss.ID == id {
				return Expectation{Operation: 7}, true
			}
		}
		return Expectation{}, false
	}
}

// An alert that an operation expects keeps its episode and says so to the page; nothing is sent, not even its end.
func TestAnExpectedAlertHasItsEpisodeAndSendsNothing(t *testing.T) {
	r := newRig(t)
	r.e.SetExpected(expecting(lost.ID))
	r.tick(lost)
	r.clk.Advance(3 * time.Minute)
	r.tick(lost)
	if got := r.phases(); got != "" {
		t.Fatalf("sent: %q", got)
	}
	if len(r.episodes("open")) != 1 {
		t.Fatalf("episodes: %+v", r.episodes("open"))
	}
	if x, ok := r.e.ExpectedBy("c", lost.ID); !ok || x.Operation != 7 {
		t.Fatalf("expected by: %+v %v", x, ok)
	}
	if _, ok := r.e.ExpectedBy("other", lost.ID); ok {
		t.Fatal("another cluster")
	}
	if a := r.alert(lost.ID); a.Notified != 0 {
		t.Fatalf("notified: %+v", a)
	}
	// It goes: its end is not sent either (who heard no start hears no end).
	r.clk.Advance(time.Minute)
	r.tick()
	r.clk.Advance(3 * time.Minute)
	r.tick()
	if got := r.phases(); got != "" {
		t.Fatalf("end sent: %q", got)
	}
	if _, ok := r.e.ExpectedBy("c", lost.ID); ok {
		t.Fatal("still expected once gone")
	}
}

// One alert that nobody expected is sent as always, in the same cycle as one that is expected: an expected alert takes no channel
// from another one.
func TestAnExpectedAlertTakesNoChannelFromAnother(t *testing.T) {
	r := newRig(t)
	r.e.SetExpected(expecting(lost.ID))
	r.tick(lost, other)
	r.clk.Advance(3 * time.Minute)
	r.tick(lost, other)
	if got := r.phases(); got != "broker_lost:9:start" {
		t.Fatalf("sent: %q", got)
	}
	if len(r.episodes("open")) != 2 {
		t.Fatalf("episodes: %+v", r.episodes("open"))
	}
}

// An alert that was heard before the operation is never expected: it goes on and its end is sent.
func TestAnAlertHeardBeforeIsNeverExpected(t *testing.T) {
	r := newRig(t)
	r.tick(lost)
	r.clk.Advance(3 * time.Minute)
	r.tick(lost)
	if got := r.phases(); got != "machine_lost:kafka-b:start" {
		t.Fatalf("start: %q", got)
	}
	r.e.SetExpected(expecting(lost.ID))
	r.clk.Advance(time.Minute)
	r.tick(lost)
	if _, ok := r.e.ExpectedBy("c", lost.ID); ok {
		t.Fatal("an alert already heard is expected")
	}
	r.clk.Advance(time.Minute)
	r.tick()
	r.clk.Advance(3 * time.Minute)
	r.tick()
	if got := r.phases(); got != "machine_lost:kafka-b:start machine_lost:kafka-b:end" {
		t.Fatalf("end: %q", got)
	}
}

// With no hook, nothing changes; an event expected is left out of the batch for good.
func TestExpectedEventsAreLeftOut(t *testing.T) {
	r := rigOf(t, "en")
	rule := config.EventRule{Name: "brokers", Types: []string{"broker_left", "broker_joined"}}
	left := journalEvent("broker_left", "3", at14(6, 0), "")
	if !r.notify("c", rule, left) {
		t.Fatal("no hook: the event must be sent")
	}
	r.e.SetExpectedEvents(func(_ string, ev store.Event) (Expectation, bool) {
		return Expectation{Operation: 7}, ev.Subject == "3"
	})
	if r.notify("c", rule, left) {
		t.Fatal("an expected event was sent")
	}
	if !r.notify("c", rule, journalEvent("broker_left", "4", at14(6, 1), "")) {
		t.Fatal("an event that is not expected must be sent")
	}
}

// An alert held back that then puts partitions under their minimum is not expected any more at the next pass: it goes out.
func TestAHeldLossThatGoesUnderTheMinimumIsSent(t *testing.T) {
	r := newRig(t)
	r.e.SetExpected(func(_ string, iss *diag.Issue) (Expectation, bool) {
		return Expectation{Operation: 7}, iss.Counts.UnderMinISR == 0
	})
	r.tick(lost)
	r.clk.Advance(3 * time.Minute)
	r.tick(lost)
	if got := r.phases(); got != "" {
		t.Fatalf("sent while held: %q", got)
	}
	worse := lost
	worse.Counts.UnderMinISR = 2
	r.clk.Advance(time.Minute)
	r.tick(worse)
	if got := r.phases(); got != "machine_lost:kafka-b:start" {
		t.Fatalf("sent: %q", got)
	}
}
