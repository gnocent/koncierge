package alerts

import (
	"strings"
	"testing"
	"time"
)

// What is held on a channel is not told there afterwards: no end, and no comment. The export reads the alert once,
// at its opening, and its end.
func TestEndOfAHeldAlertIsNotSentOnTheHeldChannel(t *testing.T) {
	r := newRig(t)
	r.rootThen(rack, lag)
	r.clk.Advance(time.Minute)
	r.tick(rack) // the linked alert is gone ...
	r.clk.Advance(3 * time.Minute)
	r.tick(rack)
	r.clk.Advance(time.Minute)
	r.tick() // ... and its root
	r.clk.Advance(3 * time.Minute)
	r.tick()
	if got := r.phases(); got != "rack_lost:dc-b:start rack_lost:dc-b:end" {
		t.Errorf("channel: %s", got)
	}
	if got := r.journal(); got != "rack_lost:dc-b:start growing_lag:start growing_lag:end rack_lost:dc-b:end" {
		t.Errorf("journal: %s", got)
	}
}

func TestCommentOnAHeldAlertIsNotSentOnTheHeldChannel(t *testing.T) {
	r := newRig(t)
	r.commented(20, &fakeCommenter{})
	r.rootThen(rack, lag)
	r.waitComment(lag.ID)
	r.until("the comment in the journal", func() bool { return strings.Contains(r.journal(), "growing_lag:comment") })
	r.e.Deliver(r.ctx)
	if got := r.phases(); got != "rack_lost:dc-b:start rack_lost:dc-b:comment" {
		t.Errorf("channel: %s", got)
	}
}

// A start that reached the channel since frees it: it hears the end.
func TestChannelThatHeardAStartHearsTheEnd(t *testing.T) {
	r := newRig(t)
	r.rootThen(rack, lag)
	off := lag
	off.Total, off.Link = 4, linkOn(rack.ID, 3, 4, true)
	r.grow(off, rack)
	r.tick(rack)
	r.clk.Advance(3 * time.Minute)
	r.tick(rack)
	if got := r.phases(); got != "rack_lost:dc-b:start growing_lag:start growing_lag:end" {
		t.Errorf("channel: %s", got)
	}
}
