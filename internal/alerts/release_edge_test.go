package alerts

import (
	"testing"
	"time"
)

// A start of the root given up (tries spent) is neither received nor queued: the linked alert is released there.
func TestRootStartGivenUpReleasesTheLinkedAlert(t *testing.T) {
	r := newRig(t)
	r.code = 500 // the channel is down
	r.tick(rack)
	r.clk.Advance(3 * time.Minute)
	r.tick(rack)
	r.clk.Advance(time.Minute)
	r.tick(rack, lag)
	r.clk.Advance(3 * time.Minute)
	r.tick(rack, lag)
	if h := r.stored(lag.ID).Link.Held; len(h) != 1 {
		t.Fatalf("held %v: the start of the root waits in its queue", h)
	}
	for range maxTries + 2 { // thirty tries spent
		r.clk.Advance(2 * time.Hour)
		r.e.Deliver(r.ctx)
	}
	r.code = 200
	r.tick(rack, lag)
	if got := r.phases(); got != "growing_lag:start" {
		t.Errorf("channel: %s", got)
	}
	if l := r.stored(rack.ID).Link; len(l.Channels) != 0 {
		t.Errorf("root: %+v", l)
	}
}

// The root is deleted between two passes (Retire, a cut): the next Observe releases.
func TestRootRetiredReleasesTheLinkedAlert(t *testing.T) {
	r := newRig(t)
	r.rootThen(rack, lag)
	if _, err := r.st.RetireAlert(r.ctx, "c", rack.ID); err != nil {
		t.Fatal(err)
	}
	r.tick(lag)
	if got := r.phases(); got != "rack_lost:dc-b:start growing_lag:start" {
		t.Errorf("channel: %s", got)
	}
}

// A linked alert that is absent keeps what it holds: released if it comes back, silent if it ends.
func TestAbsentLinkedAlertKeepsWhatItHolds(t *testing.T) {
	r := newRig(t)
	r.rootThen(rack, lag)
	r.clk.Advance(time.Minute)
	r.tick(rack) // lag is absent
	r.clk.Advance(time.Minute)
	r.tick() // the root goes too
	r.clk.Advance(3 * time.Minute)
	r.tick(lag) // the root's end; lag is back
	if got := r.phases(); got != "rack_lost:dc-b:start rack_lost:dc-b:end growing_lag:start" {
		t.Errorf("back: %s", got)
	}

	r = newRig(t)
	r.rootThen(rack, lag)
	r.clk.Advance(time.Minute)
	r.tick(rack)
	r.clk.Advance(time.Minute)
	r.tick()
	r.clk.Advance(3 * time.Minute)
	r.tick() // both are gone: the end of lag stays silent
	if got := r.phases(); got != "rack_lost:dc-b:start rack_lost:dc-b:end" {
		t.Errorf("ended: %s", got)
	}
}
