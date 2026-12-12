package alerts

import (
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

func (r *rig) silence(object string) {
	r.t.Helper()
	if _, err := r.st.AddSilence(r.ctx, store.Silence{Cluster: "c", Object: object, Until: r.clk.Now().Add(time.Hour).UnixMilli(), Author: "me"}); err != nil {
		r.t.Fatal(err)
	}
}

// The root goes: its end is awaited, the linked alert is released at once, and the journal does not read it twice.
func TestLinkedAlertIsReleasedWhenItsRootGoes(t *testing.T) {
	r := newRig(t)
	r.rootThen(rack, lag)
	bare := lag // without its root, Correlate draws no link
	bare.Link = nil
	r.clk.Advance(time.Minute)
	r.tick(bare) // the root is absent
	if got := r.phases(); got != "rack_lost:dc-b:start" {
		t.Fatalf("before the end: %s", got)
	}
	r.clk.Advance(3 * time.Minute)
	r.tick(bare)
	if got := r.phases(); got != "rack_lost:dc-b:start rack_lost:dc-b:end growing_lag:start" {
		t.Errorf("channel: %s", got)
	}
	if l := r.stored(lag.ID).Link; len(l.Held) != 0 || len(l.HeldMore) != 0 {
		t.Errorf("link: %+v", l)
	}
	if got := strings.Count(r.journal(), "growing_lag:start"); got != 1 {
		t.Errorf("journal: %s", r.journal())
	}
}

// A silence put on the root after its start releases the linked alert, even when the reading is incomplete, and the
// end of the root waits for its date; a restart in the middle changes nothing.
func TestSilenceOnTheRootReleasesAndSurvivesARestart(t *testing.T) {
	r := newRig(t)
	r.rootThen(rack, lag)
	r.silence("rack_lost")
	r.e = New(r.cfg, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := r.e.Observe(r.ctx, "c", nil, false); err != nil {
		t.Fatal(err)
	}
	r.e.Deliver(r.ctx)
	if got := r.phases(); got != "rack_lost:dc-b:start growing_lag:start" {
		t.Fatalf("channel: %s", got)
	}
	// Once only.
	r.clk.Advance(time.Minute)
	r.tick(rack, lag)
	if got := r.phases(); got != "rack_lost:dc-b:start growing_lag:start" {
		t.Errorf("again: %s", got)
	}
}

// The silence of the linked alert itself delays its release.
func TestSilenceOnTheLinkedAlertDelaysItsRelease(t *testing.T) {
	r := newRig(t)
	r.rootThen(rack, lag)
	r.silence("growing_lag")
	r.clk.Advance(time.Minute)
	r.tick(lag)
	r.clk.Advance(3 * time.Minute)
	r.tick(lag)
	if got := r.phases(); got != "rack_lost:dc-b:start rack_lost:dc-b:end" {
		t.Errorf("channel: %s", got)
	}
	if h := r.stored(lag.ID).Link.Held; len(h) != 1 {
		t.Errorf("held %v", h)
	}
}

// The released start says which root it coincided with, and whether it is over: in the message, as text and as JSON.
func TestReleasedStartSaysWhatItWasLinkedTo(t *testing.T) {
	r := newRig(t)
	r.rootThen(rack, lag)
	r.clk.Advance(time.Minute)
	r.tick(lag)
	r.clk.Advance(3 * time.Minute)
	r.tick(lag)
	r.mu.Lock()
	defer r.mu.Unlock()
	var got *Notification
	for i := range r.got {
		if r.got[i].ID == lag.ID {
			got = &r.got[i]
		}
	}
	if got == nil || got.WasLinked == nil || *got.WasLinked != (WasLinked{ID: rack.ID, Kind: "rack_lost", Subject: "dc-b", Ended: true}) {
		t.Fatalf("message: %+v", got)
	}
	if !strings.Contains(got.Text(), "Coincided with rack_lost dc-b, which is over") {
		t.Errorf("text: %s", got.Text())
	}
	if b, _ := json.Marshal(got); !strings.Contains(string(b), `"was_linked":{"id":"rack_lost:dc-b","kind":"rack_lost","subject":"dc-b","ended":true}`) {
		t.Errorf("json: %s", b)
	}
}

// A root absent for less than the minimal duration is not over: the release it causes (a silence) does not say so.
func TestReleasedStartDoesNotSayEndedWhileTheRootIsOnlyAbsent(t *testing.T) {
	r := newRig(t)
	r.rootThen(rack, lag)
	r.silence("rack_lost")
	bare := lag
	bare.Link = nil
	r.clk.Advance(time.Minute)
	r.tick(bare) // the root is absent for one minute
	r.mu.Lock()
	defer r.mu.Unlock()
	var got *Notification
	for i := range r.got {
		if r.got[i].ID == lag.ID {
			got = &r.got[i]
		}
	}
	if got == nil || got.WasLinked == nil || got.WasLinked.Ended {
		t.Fatalf("message: %+v", got)
	}
}

// A list cut short shows its biggest objects, not the newest: its names say nothing of what a channel lacks, only its total does.
func TestExceedsComparesNamesOnlyOnAWholeList(t *testing.T) {
	heard := &store.Told{Severity: diag.Warn, Total: 60, Items: []string{"a", "b"}}
	cut := &store.Alert{Severity: diag.Warn, Total: 60, Items: []string{"a", "c"}}
	if exceeds(cut, heard) {
		t.Error("a cut list names other objects at the same total")
	}
	whole := &store.Alert{Severity: diag.Warn, Total: 2, Items: []string{"a", "c"}}
	if !exceeds(whole, &store.Told{Severity: diag.Warn, Total: 2, Items: []string{"a", "b"}}) {
		t.Error("a whole list names a new object")
	}
}
