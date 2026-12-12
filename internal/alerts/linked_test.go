package alerts

import (
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

var (
	rack = diag.Issue{ID: "rack_lost:dc-b", Kind: diag.KindRackLost, Severity: diag.Severe, Subject: "dc-b", Total: 1, Focus: diag.Focus{Brokers: []int32{4, 5}}}
	lag  = diag.Issue{ID: "growing_lag", Kind: diag.KindGrowingLag, Severity: diag.Warn, Total: 3,
		Link: &diag.LinkTo{Root: rack.ID, Touching: diag.Touching{Touch: 3, Of: 3, Complete: true}}}
)

func (r *rig) stored(id string) store.Alert {
	r.t.Helper()
	as, _ := r.st.Alerts(r.ctx, "c")
	for _, a := range as {
		if a.ID == id {
			return a
		}
	}
	r.t.Fatalf("no alert %s", id)
	return store.Alert{}
}

func TestWindowBounds(t *testing.T) {
	const o = int64(10_000_000)
	for _, c := range []struct {
		at   int64
		want bool
	}{{o - 120_000, true}, {o - 120_001, false}, {o, true}, {o + 1_800_000, true}, {o + 1_800_001, false}} {
		if got := inWindow(c.at, o); got != c.want {
			t.Errorf("%d: %v", c.at-o, got)
		}
	}
}

// A problem that opens inside the window of the root is linked to it (its start is then held: held_test.go).
func TestLinkIsSetInTheWindowAndMessagesAreTheSame(t *testing.T) {
	r := newRig(t)
	r.tick(rack)
	r.clk.Advance(time.Minute)
	r.tick(rack, lag)
	r.clk.Advance(3 * time.Minute)
	r.tick(rack, lag)
	if got := r.phases(); got != "rack_lost:dc-b:start" { // held since step 10
		t.Fatalf("messages: %s", got)
	}
	root, a := r.stored(rack.ID), r.stored(lag.ID)
	if len(root.Link.Channels) != 1 || root.Link.Channels[0] != ChannelWebhook || root.Link.Opened != root.Since || len(root.Link.Brokers) != 2 {
		t.Errorf("root: %+v", root.Link)
	}
	ep, _ := r.st.EpisodeOf(r.ctx, "c", rack.ID)
	if a.Link.Root != rack.ID || a.Link.Episode != ep || a.Link.Touch != 3 || a.Link.Of != 3 || a.Link.At != a.Since {
		t.Errorf("linked: %+v", a.Link)
	}
}

// Past the window, or with no root sent yet, there is no link.
func TestNoLinkOutsideTheWindowOrWithoutAStartedRoot(t *testing.T) {
	r := newRig(t)
	r.tick(lag) // the root is not there
	if l := r.stored(lag.ID).Link; l.Root != "" {
		t.Errorf("no root: %+v", l)
	}
	r = newRig(t)
	r.opened(rack)
	r.clk.Advance(31 * time.Minute)
	r.tick(rack, lag)
	r.clk.Advance(3 * time.Minute)
	r.tick(rack, lag)
	if l := r.stored(lag.ID).Link; l.Root != "" {
		t.Errorf("out of the window: %+v", l)
	}
	if got := r.phases(); got != "rack_lost:dc-b:start growing_lag:start" {
		t.Errorf("messages: %s", got)
	}
}

// A growth of an alert in the window is linked too; a kind that is never linked is not.
func TestLinkAtGrowthAndNeverForAnUnlinkedKind(t *testing.T) {
	r := newRig(t)
	r.opened(rack)
	bare := lag
	bare.Link, bare.Total = nil, 1
	r.opened(rack, bare)
	if l := r.stored(lag.ID).Link; l.Root != "" {
		t.Fatalf("%+v", l)
	}
	grown := lag
	grown.Severity, grown.Total = diag.Severe, 3
	r.clk.Advance(time.Minute)
	r.tick(rack, grown)
	if l := r.stored(lag.ID).Link; l.Root != rack.ID {
		t.Errorf("growth in the window: %+v", l)
	}
	disk := diag.Issue{ID: "disk_full", Kind: diag.KindDiskFull, Severity: diag.Severe, Total: 1, Link: lag.Link}
	r.opened(rack, disk)
	if l := r.stored(disk.ID).Link; l.Root != "" {
		t.Errorf("never linked: %+v", l)
	}
}

// A linked alert sent before its root was announced (the root waits as long but opened later) is marked with it as soon as the
// root is, its start staying sent: the page and the export say it coincides, nothing is held back (D14).
func TestAnAlertSentBeforeItsRootIsMarkedWithItWithoutBeingHeld(t *testing.T) {
	r := newRig(t)
	r.tick(lag)
	r.clk.Advance(time.Minute)
	r.tick(rack, lag) // the root opens later than lag
	r.clk.Advance(time.Minute)
	r.tick(rack, lag) // lag is sent, the root is not announced yet
	if got := r.phases(); got != "growing_lag:start" {
		t.Fatalf("messages: %s", got)
	}
	r.clk.Advance(time.Minute)
	r.tick(rack, lag) // the root is announced
	if got := r.phases(); got != "growing_lag:start rack_lost:dc-b:start" {
		t.Fatalf("messages: %s", got)
	}
	r.clk.Advance(time.Minute)
	r.tick(rack, lag) // lag is judged again once its root stands
	l := r.stored(lag.ID).Link
	if l.Root != rack.ID || l.Episode == 0 || len(l.Held) != 0 || len(l.HeldMore) != 0 {
		t.Errorf("marked, not held: %+v", l)
	}
}

// An alert opened after the window of the root is not marked with it later on.
func TestAnAlertSentAfterTheWindowIsNeverMarkedLater(t *testing.T) {
	r := newRig(t)
	r.opened(rack)
	r.clk.Advance(40 * time.Minute)
	r.tick(rack, lag)
	r.clk.Advance(3 * time.Minute)
	r.tick(rack, lag)
	r.clk.Advance(time.Minute)
	r.tick(rack, lag)
	if l := r.stored(lag.ID).Link; l.Root != "" {
		t.Errorf("%+v", l)
	}
}
