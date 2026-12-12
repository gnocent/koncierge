package alerts

import (
	"testing"
	"time"
)

// A linked alert is judged again on what it shows: the objects no longer touch the root (a reassignment).
func TestHeldAlertWhoseObjectsLeftTheRootIsReleased(t *testing.T) {
	r := newRig(t)
	r.rootThen(rack, lag)
	off := lag
	off.Link = nil
	r.clk.Advance(time.Minute)
	r.tick(rack, off)
	if got := r.phases(); got != "rack_lost:dc-b:start growing_lag:start" {
		t.Errorf("channel: %s", got)
	}
}

// Past 50 objects the list is cut short: one off the root takes the place of another, the total is unchanged, and the
// link of the reading says that not all touch the root any more.
func TestHeldAlertWithAnObjectOffTheRootAtTheSameTotalIsReleased(t *testing.T) {
	r := newRig(t)
	r.rootThen(rack, lag)
	off := lag
	off.Link = linkOn(rack.ID, 2, 3, true)
	r.clk.Advance(time.Minute)
	r.tick(rack, off)
	if got := r.phases(); got != "rack_lost:dc-b:start growing_lag:start" {
		t.Errorf("channel: %s", got)
	}
}

// A linked alert that went and came back after the window of its root is a new problem: it is sent.
func TestHeldAlertThatComesBackAfterTheWindowIsReleased(t *testing.T) {
	r := newRig(t)
	r.rootThen(rack, lag)
	r.clk.Advance(35 * time.Minute)
	r.tick(rack) // it is absent for a moment
	r.clk.Advance(time.Minute)
	r.tick(rack, lag)
	if got := r.phases(); got != "rack_lost:dc-b:start growing_lag:start" {
		t.Errorf("channel: %s", got)
	}
}

// A root that blinks for one reading releases nothing: without it Correlate draws no link, and the linked alert still
// holds until the root has been absent for the minimal duration.
func TestRootAbsentOneReadingReleasesNothing(t *testing.T) {
	r := newRig(t)
	r.rootThen(rack, lag)
	noLink := lag
	noLink.Link = nil
	r.clk.Advance(time.Minute)
	r.tick(noLink) // the root is absent
	r.clk.Advance(30 * time.Second)
	r.tick(rack, lag) // and back
	if got := r.phases(); got != "rack_lost:dc-b:start" {
		t.Errorf("channel: %s", got)
	}
	if h := r.stored(lag.ID).Link.Held; len(h) != 1 {
		t.Errorf("held %v", h)
	}
}

// A linked alert that came back after the window is released, whatever the pass that sees it: it returned under a
// silence and the silence ends later, when nothing says it returned any more.
func TestLinkedAlertBackAfterTheWindowUnderASilenceIsReleasedWhenItEnds(t *testing.T) {
	r := newRig(t)
	r.rootThen(rack, lag)
	r.silence("growing_lag")
	r.clk.Advance(time.Minute)
	r.tick(rack) // the linked alert is absent
	r.clk.Advance(35 * time.Minute)
	r.tick(rack, lag) // back, out of the window of its root, under its silence
	r.clk.Advance(time.Hour)
	r.tick(rack, lag) // the silence is over
	if got := r.phases(); got != "rack_lost:dc-b:start growing_lag:start" {
		t.Errorf("channel: %s", got)
	}
}
