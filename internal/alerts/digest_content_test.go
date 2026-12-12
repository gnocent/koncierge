package alerts

import (
	"strings"
	"testing"
	"time"

	"koncierge/internal/store"
)

// The linked alerts that the channel does not know are told for a root that goes on, and not for one that is over.
func TestDigestTellsTheLinkedAlertsOfARootKeptByTheCap(t *testing.T) {
	r := newRig(t)
	_, ep := r.cappedRoot()
	start := Notification{Cluster: "c", ID: rack.ID, Kind: rack.Kind, Severity: "warn", Phase: PhaseStart, Episode: ep}
	n := r.e.buildDigest(r.ctx, "webhook", "c", []store.Outgoing{lineOf(t, start)}, 99)
	if d := n.Digest; d.List[0].Linked != 1 || d.Linked != 1 {
		t.Fatalf("%+v", d)
	}
	if body := n.digestBody(); !strings.Contains(body, "and 1 linked alert") {
		t.Fatalf("body: %q", body)
	}
	end := start
	end.Phase = PhaseEnd
	n = r.e.buildDigest(r.ctx, "webhook", "c", []store.Outgoing{lineOf(t, start), lineOf(t, end)}, 99)
	if d := n.Digest; d.Linked != 0 || d.Ended != 1 {
		t.Fatalf("a root that is over tells no linked alert: %+v", d)
	}
}

// What is told stays short: kinds (three, the others counted), five names, those over, the events by rule.
func TestDigestBodyTellsKindsFiveNamesOverAndEvents(t *testing.T) {
	r := newRig(t)
	var lines []store.Outgoing
	for i, kind := range []string{"k1", "k1", "k1", "k2", "k2", "k3", "k4"} {
		id := string(rune('a' + i))
		lines = append(lines, lineOf(t, Notification{Cluster: "c", ID: id, Kind: kind, Severity: "warn", Phase: PhaseStart, Episode: int64(i + 1)}))
	}
	lines = append(lines,
		lineOf(t, Notification{Cluster: "c", ID: "a", Kind: "k1", Severity: "warn", Phase: PhaseEnd, Episode: 1}),
		lineOf(t, Notification{Cluster: "c", ID: "event:r1", Phase: PhaseEvent, Subject: "r1", Total: 5}))
	n := r.e.buildDigest(r.ctx, "webhook", "c", lines, 99)
	d := n.Digest
	if len(d.List) != 7 || len(d.Top) != 5 || d.More != 2 || d.Ended != 1 || len(d.Types) != 4 {
		t.Fatalf("%+v", d)
	}
	body := n.rendered().digestBody()
	for _, want := range []string{"By kind: k1 3, k2 2, k3 1 and 1 more kinds", " and 2 more", "k1 (over)", "Over: 1", "Events: r1 5"} {
		if !strings.Contains(body, want) {
			t.Errorf("%q is not in %q", want, body)
		}
	}
}

// A digest that waited says the linked alerts of when it leaves: one released since is no longer told as unknown.
func TestDigestRefreshesItsLinkedAlertsWhenItLeaves(t *testing.T) {
	r := newRig(t)
	root, _ := r.cappedRoot()
	r.clk.Advance(time.Hour)
	r.mu.Lock()
	r.code = 500
	r.mu.Unlock()
	r.tick(root, lag) // the digest is made, tells one linked alert, and fails
	if d, _ := r.outboxPhases(); d != 1 {
		t.Fatalf("%d digests in the queue", d)
	}
	a := r.stored(lag.ID)
	a.Link.Held = nil // the linked alert was released on another channel's account: this one hears it itself
	if err := r.st.PutAlert(r.ctx, a); err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	r.code = 200
	r.mu.Unlock()
	r.clk.Advance(time.Hour)
	r.e.Deliver(r.ctx)
	got := r.digestsGot()
	if len(got) != 1 || got[0].Digest.Linked != 0 || got[0].Digest.Top[0].Linked != 0 {
		t.Fatalf("digests: %+v", got)
	}
}
