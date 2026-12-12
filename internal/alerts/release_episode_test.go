package alerts

import (
	"testing"
	"time"
)

// A linked alert under a silence outlives its root: the root ends, comes back (a new episode), and the silence ends.
// The new root is not the one the alert was held behind: the alert is released.
func TestLinkedAlertAfterItsRootCameBackIsReleased(t *testing.T) {
	r := newRig(t)
	r.rootThen(rack, lag)
	r.silence("growing_lag")
	r.clk.Advance(time.Minute)
	r.tick(lag) // the root is absent
	r.clk.Advance(3 * time.Minute)
	r.tick(lag) // its end goes; the linked alert, silenced, waits
	r.tick(rack, lag)
	r.clk.Advance(3 * time.Minute)
	r.tick(rack, lag) // the root is back, in another episode
	if got := r.phases(); got != "rack_lost:dc-b:start rack_lost:dc-b:end rack_lost:dc-b:start" {
		t.Fatalf("before the end of the silence: %s", got)
	}
	r.clk.Advance(2 * time.Hour)
	r.tick(rack, lag)
	if got := r.phases(); got != "rack_lost:dc-b:start rack_lost:dc-b:end rack_lost:dc-b:start growing_lag:start" {
		t.Errorf("channel: %s", got)
	}
}
