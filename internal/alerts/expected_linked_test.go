package alerts

import (
	"testing"
	"time"

	"koncierge/internal/diag"
)

var silent = diag.Issue{ID: "agent_silent:4", Kind: diag.KindAgentSilent, Severity: diag.Warn, Subject: "4", Total: 1,
	Link: linkOn(rack.ID, 1, 1, true)}

// expectingLinked is a hook that expects what is linked to the root it is given, when the reading shows that root.
func expectingLinked(kinds ...string) ExpectedLinkedFunc {
	return func(_ string, root, iss *diag.Issue) (Expectation, bool) {
		for _, k := range kinds {
			if iss.Kind == k && iss.Link != nil && iss.Link.Root == root.ID {
				return Expectation{Operation: 7}, true
			}
		}
		return Expectation{}, false
	}
}

// A linked alert that the operation expects through its root keeps its episode and sends nothing, nor its end.
func TestALinkedAlertOfAnExpectedRootIsExpectedToo(t *testing.T) {
	r := newRig(t)
	r.e.SetExpected(expecting(rack.ID))
	r.e.SetExpectedLinked(expectingLinked(diag.KindAgentSilent))
	r.tick(rack, silent)
	r.clk.Advance(3 * time.Minute)
	r.tick(rack, silent)
	if got := r.phases(); got != "" {
		t.Fatalf("sent: %q", got)
	}
	if x, ok := r.e.ExpectedBy("c", silent.ID); !ok || x.Operation != 7 {
		t.Fatalf("expected by: %+v %v", x, ok)
	}
	if len(r.episodes("open")) != 2 {
		t.Fatalf("episodes: %+v", r.episodes("open"))
	}
	if a := r.alert(silent.ID); a.Notified != 0 {
		t.Fatalf("notified: %+v", a)
	}
}

// The invariant of an expected alert: it takes a channel from no other. A real linked alert of an expected root, of a kind that the
// operation does not expect, goes out on every channel it has, the root being expected and so holding nothing back.
func TestARealLinkedAlertOfAnExpectedRootGoesOut(t *testing.T) {
	r := newRig(t)
	r.e.SetExpected(expecting(rack.ID))
	r.e.SetExpectedLinked(expectingLinked(diag.KindAgentSilent))
	r.tick(rack, lag)
	r.clk.Advance(3 * time.Minute)
	r.tick(rack, lag)
	if got := r.phases(); got != "growing_lag:start" {
		t.Fatalf("sent: %q", got)
	}
	if a := r.stored(lag.ID); a.Link.Root != "" || len(a.Link.Held) != 0 {
		t.Fatalf("linked to a root that is expected: %+v", a.Link)
	}
}

// The root of the operation ended before it was ever announced (the broker is back): the reading no longer shows it, its linked
// alert is no longer expected and goes out.
func TestALinkedAlertWhoseExpectedRootEndedGoesOut(t *testing.T) {
	r := newRig(t)
	r.e.SetExpected(expecting(rack.ID))
	r.e.SetExpectedLinked(expectingLinked(diag.KindAgentSilent))
	r.tick(rack, silent)
	r.clk.Advance(time.Minute)
	r.tick(silent)
	r.clk.Advance(3 * time.Minute)
	r.tick(silent)
	if got := r.phases(); got != "agent_silent:4:start" {
		t.Fatalf("sent: %q", got)
	}
	if _, ok := r.e.ExpectedBy("c", silent.ID); ok {
		t.Fatal("still expected")
	}
}

// A root announced at 02:00 is never expected by the engine (it only asks about what was never announced): the operation that starts
// later does not expect what is linked to it either, even if its own rule would expect the root. A true alert is not masked.
func TestALinkedAlertOfARootAnnouncedBeforeTheOperationIsNotExpected(t *testing.T) {
	r := newRig(t)
	r.tick(rack)
	r.clk.Advance(3 * time.Minute)
	r.tick(rack)
	if a := r.alert(rack.ID); a.Notified == 0 {
		t.Fatalf("the root should be announced: %+v", a)
	}
	r.e.SetExpected(expecting(rack.ID))
	r.e.SetExpectedLinked(expectingLinked(diag.KindAgentSilent))
	r.tick(rack, silent)
	r.clk.Advance(3 * time.Minute)
	r.tick(rack, silent)
	if x, ok := r.e.ExpectedBy("c", silent.ID); ok {
		t.Fatalf("expected by %+v", x)
	}
	if a := r.alert(silent.ID); a.Notified == 0 {
		t.Fatalf("the alert was never announced nor held: %+v", a)
	}
}
