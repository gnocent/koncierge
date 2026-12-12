package alerts

import (
	"slices"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// grow makes the alert show one object more and lets the growth last until it is told.
func (r *rig) grow(l diag.Issue, root diag.Issue) {
	r.t.Helper()
	r.tick(root, l)
	r.clk.Advance(3 * time.Minute)
	r.tick(root, l)
}

// A growth held on a channel that was served, in the window, on objects that touch the root: HeldMore, nothing sent.
func TestGrowthIsHeldOnAChannelThatHeardTheStart(t *testing.T) {
	r := newRig(t)
	early := lag // lag opens before its root: it is heard
	early.Link, early.Total = nil, 2
	r.opened(early)
	r.tick(early, rack)
	r.clk.Advance(3 * time.Minute)
	r.tick(early, rack)
	grown := lag
	grown.Total = 3
	r.clk.Advance(time.Minute)
	r.grow(grown, rack)
	if got := r.phases(); got != "growing_lag:start rack_lost:dc-b:start" {
		t.Fatalf("messages: %s", got)
	}
	l := r.stored(lag.ID).Link
	if l.Root != rack.ID || !slices.Equal(l.HeldMore, []string{ChannelWebhook}) || len(l.Held) != 0 {
		t.Errorf("link: %+v", l)
	}
}

// A growth on an object off the root is sent: the channel leaves the held lists and hears the end.
func TestGrowthOffTheRootIsSentAndFreesTheChannel(t *testing.T) {
	r := newRig(t)
	r.rootThen(rack, lag)
	if h := r.stored(lag.ID).Link.Held; len(h) != 1 {
		t.Fatalf("held %v", h)
	}
	off := lag
	off.Total, off.Link = 4, linkOn(rack.ID, 3, 4, true)
	r.grow(off, rack)
	if got := r.phases(); got != "rack_lost:dc-b:start growing_lag:start" {
		t.Fatalf("messages: %s", got)
	}
	if l := r.stored(lag.ID).Link; len(l.Held) != 0 || len(l.HeldMore) != 0 {
		t.Errorf("link: %+v", l)
	}
	r.clk.Advance(time.Minute)
	r.tick(rack)
	r.clk.Advance(3 * time.Minute)
	r.tick(rack)
	if got := r.phases(); got != "rack_lost:dc-b:start growing_lag:start growing_lag:end" {
		t.Errorf("the end goes: %s", got)
	}
}

// A growth in severity beyond what was told is sent, and so is a growth after the window.
func TestGrowthWorseOrLateIsSent(t *testing.T) {
	r := newRig(t)
	r.rootThen(rack, lag)
	worse := lag
	worse.Total, worse.Severity = 4, diag.Severe
	worse.Link = linkOn(rack.ID, 4, 4, true)
	r.grow(worse, rack)
	if got := r.phases(); got != "rack_lost:dc-b:start growing_lag:start" {
		t.Errorf("worse: %s", got)
	}
	r = newRig(t)
	r.rootThen(rack, lag)
	r.clk.Advance(31 * time.Minute)
	late := lag
	late.Total, late.Link = 4, linkOn(rack.ID, 4, 4, true)
	r.grow(late, rack)
	if got := r.phases(); got != "rack_lost:dc-b:start growing_lag:start" {
		t.Errorf("late: %s", got)
	}
}

// A growth held, then gone again: the channel has what the release would tell it, so the release tells it nothing.
func TestResorbedGrowthIsNotSentAgainWhenItsRootGoes(t *testing.T) {
	r := newRig(t)
	early := lag // lag opens before its root: it is heard
	early.Link, early.Total = nil, 2
	r.opened(early)
	r.tick(early, rack)
	r.clk.Advance(3 * time.Minute)
	r.tick(early, rack)
	grown := lag
	grown.Total = 3
	r.clk.Advance(time.Minute)
	r.grow(grown, rack)
	if h := r.stored(lag.ID).Link.HeldMore; len(h) != 1 {
		t.Fatalf("held more %v", h)
	}
	back := lag
	back.Total = 2
	r.clk.Advance(time.Minute)
	r.tick(rack, back)
	r.clk.Advance(time.Minute)
	r.tick(back) // the root is absent
	r.clk.Advance(3 * time.Minute)
	r.tick(back) // and gone
	if got := r.phases(); got != "growing_lag:start rack_lost:dc-b:start rack_lost:dc-b:end" {
		t.Errorf("channel: %s", got)
	}
	// What the channel lacks stays noted: it is judged again, and told at the first excess.
	if l := r.stored(lag.ID).Link; len(l.HeldMore) != 1 || l.Heard == nil {
		t.Errorf("link: %+v", l)
	}
	r.clk.Advance(time.Minute)
	r.tick(back)
	if got := r.phases(); got != "growing_lag:start rack_lost:dc-b:start rack_lost:dc-b:end" {
		t.Errorf("still resorbed: %s", got)
	}
	r.clk.Advance(time.Minute)
	r.tick(grown) // it grows again, the root being gone: the channel is told
	if got := r.phases(); got != "growing_lag:start rack_lost:dc-b:start rack_lost:dc-b:end growing_lag:start" {
		t.Errorf("grown again: %s", got)
	}
	if l := r.stored(lag.ID).Link; len(l.HeldMore) != 0 || l.Heard != nil {
		t.Errorf("link after: %+v", l)
	}
}

// A growth held that is still there when the root goes is sent: the channel does not have it.
func TestHeldGrowthIsSentWhenItsRootGoes(t *testing.T) {
	r := newRig(t)
	early := lag
	early.Link, early.Total = nil, 2
	r.opened(early)
	r.tick(early, rack)
	r.clk.Advance(3 * time.Minute)
	r.tick(early, rack)
	grown := lag
	grown.Total = 3
	r.clk.Advance(time.Minute)
	r.grow(grown, rack)
	r.clk.Advance(time.Minute)
	r.tick(grown)
	r.clk.Advance(3 * time.Minute)
	r.tick(grown)
	if got := r.phases(); got != "growing_lag:start rack_lost:dc-b:start rack_lost:dc-b:end growing_lag:start" {
		t.Errorf("channel: %s", got)
	}
}

// A root that ended and came back under the same identifier is another episode: what was linked to the first one is not
// held behind it.
func TestNothingIsHeldBehindAnotherEpisodeOfTheRoot(t *testing.T) {
	r := newRig(t)
	r.rootThen(rack, lag)
	root, a := r.stored(rack.ID), r.stored(lag.ID)
	if err := r.st.DeleteAlert(r.ctx, "c", rack.ID); err != nil { // the first episode of the root closes
		t.Fatal(err)
	}
	if err := r.st.PutAlert(r.ctx, root); err != nil { // the same identifier is there again, in a new episode
		t.Fatal(err)
	}
	iss := lag
	got, err := r.e.held(r.ctx, &iss, &a, nil, []string{ChannelWebhook}, map[string]*store.Alert{root.ID: &root}, map[string]bool{root.ID: true}, nil)
	if err != nil || len(got) != 0 {
		t.Errorf("held %v (%v)", got, err)
	}
}
