package collector

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/store"
)

// gaps lists the collection_gap events of the journal, oldest first.
func (r *rig) gaps() []store.Event {
	r.t.Helper()
	evs, _, err := r.hist.Events(r.ctx, 0, r.clk.Now().UnixMilli()+1, []string{store.EvCollectionGap}, 100, nil)
	if err != nil {
		r.t.Fatal(err)
	}
	for i, j := 0, len(evs)-1; i < j; i, j = i+1, j-1 {
		evs[i], evs[j] = evs[j], evs[i]
	}
	return evs
}

// While Koncierge is stopped nothing is read: the first capture of the next run says so, as an event
// dated by the two captures around the stop, and the views of the past say "unknown" there, even when
// the stop is shorter than the delay after which a capture stops answering for the slots without one.
func TestAStopOfTheCollectionIsADatedGap(t *testing.T) {
	r := newRig(t)
	r.run(8)
	if g := r.gaps(); len(g) != 0 {
		t.Fatalf("a gap in a run that was never stopped: %+v", g)
	}
	before := r.coll.Latest().Topology.At
	r.coll.flush(r.ctx)
	r.hist.Close()
	r.clk.Advance(3 * time.Minute) // under the five minutes of the timeline, over three intervals
	r.open()
	r.run(1)
	after := r.coll.Latest().Topology.At
	gaps := r.gaps()
	if len(gaps) != 1 {
		t.Fatalf("%d gap events, want 1: %+v", len(gaps), gaps)
	}
	g := gaps[0]
	if g.TsLo != before || g.TsHi != after || g.Type != store.EvCollectionGap || g.Severity != store.SevInfo || g.Subject != r.cfg.ID {
		t.Errorf("gap %+v: want ]%d, %d] on %q, info", g, before, after, r.cfg.ID)
	}
	r.run(6)
	if n := len(r.gaps()); n != 1 {
		t.Errorf("%d gap events after a run that goes on, want 1", n)
	}

	// The timeline of the past: the slots that fall in the gap are unknown, those around it are not.
	to := r.clk.Now().UnixMilli()
	band, err := r.hist.Timeline(r.ctx, before-60_000, to, int((to-before+60_000)/10_000))
	if err != nil {
		t.Fatal(err)
	}
	inGap, around := 0, 0
	for _, b := range band {
		switch {
		case b.From > before+10_000 && b.To < after-10_000:
			if !b.Unknown {
				t.Errorf("slot %d-%d is in the gap and not unknown: %+v", b.From, b.To, b)
			}
			inGap++
		case b.To <= before || b.From >= after:
			if b.Unknown && !b.NoHistory {
				t.Errorf("slot %d-%d is out of the gap and unknown: %+v", b.From, b.To, b)
			}
			around++
		}
	}
	if inGap < 5 || around == 0 {
		t.Errorf("%d slots in the gap, %d around it", inGap, around)
	}
}

// A restart that takes less than three intervals is not a gap.
func TestAQuickRestartIsNoGap(t *testing.T) {
	r := newRig(t)
	r.run(8)
	r.coll.flush(r.ctx)
	r.hist.Close()
	r.clk.Advance(20 * time.Second)
	r.open()
	r.run(3)
	if g := r.gaps(); len(g) != 0 {
		t.Errorf("a quick restart is a gap: %+v", g)
	}
}

// topologyCycles runs n cycles of the topology loop, each taking the given time, as the loop does.
func (r *rig) topologyCycles(n int, took time.Duration) {
	r.t.Helper()
	slow := func(ctx context.Context) {
		r.coll.CollectTopology(ctx)
		r.clk.Advance(took)
	}
	for i := 0; i < n; i++ {
		wait := r.coll.cycle(r.ctx, r.cfg.Collect.TopologyInterval, slow, r.coll.expectNext)
		r.clk.Advance(wait)
	}
}

// The delay over which two captures are a gap follows the wait the loop plans: a cycle that takes
// 40 s is followed by 120 s, and the captures that come 160 s apart are no stop of Koncierge.
func TestASlowCycleIsNoGap(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.topologyCycles(6, 40*time.Second)
	if g := r.gaps(); len(g) != 0 {
		t.Errorf("a slow collection is told as a stop: %+v", g)
	}
}

// A cluster that is down fails its captures at the pace of the wait, 6 minutes after a budget of 2:
// that is Koncierge at work, not a stop.
func TestAFailingClusterIsNoGap(t *testing.T) {
	r := newRig(t)
	r.run(2)
	for id := int32(1); id <= 12; id++ {
		if err := r.sim.BrokerDown(id); err != nil {
			t.Fatal(err)
		}
	}
	r.topologyCycles(5, 2*time.Minute)
	if n := r.coll.Health().TopologyFailures; n != 5 {
		t.Fatalf("%d failures, want 5", n)
	}
	if g := r.gaps(); len(g) != 0 {
		t.Errorf("a cluster that is down is told as a stop of Koncierge: %+v", g)
	}
}

// A stop of Koncierge is still a gap, when what follows is a failed capture.
func TestAFirstFailedCaptureAfterAStopTellsTheGap(t *testing.T) {
	r := newRig(t)
	r.run(8)
	before := r.coll.Latest().Topology.At
	r.coll.flush(r.ctx)
	r.hist.Close()
	r.clk.Advance(3 * time.Minute)
	for id := int32(1); id <= 12; id++ {
		if err := r.sim.BrokerDown(id); err != nil {
			t.Fatal(err)
		}
	}
	r.open()
	r.coll.CollectTopology(r.ctx)
	if n := r.coll.Health().TopologyFailures; n != 1 {
		t.Fatalf("%d failures, want 1", n)
	}
	gaps := r.gaps()
	if len(gaps) != 1 || gaps[0].TsLo != before || gaps[0].TsHi != r.clk.Now().UnixMilli() {
		t.Fatalf("gaps %+v, want one from %d to %d", gaps, before, r.clk.Now().UnixMilli())
	}
}

type replayClock struct{ caughtUp bool }

func (c replayClock) CaughtUp() bool { return c.caughtUp }

// While a replay catches up the delay over which two captures are a gap is at least replayGap, whatever the wait;
// once caught up (or on a clock that is no replay) it is three times the wait again.
func TestGapOverInAReplay(t *testing.T) {
	wait := 2 * time.Minute
	if got := gapOver(replayClock{caughtUp: false}, wait); got != replayGap {
		t.Errorf("catching up: %v, want %v", got, replayGap)
	}
	if got := gapOver(replayClock{caughtUp: false}, time.Hour); got != gapFactor*time.Hour {
		t.Errorf("catching up with a long wait: %v, want %v", got, gapFactor*time.Hour)
	}
	if got := gapOver(replayClock{caughtUp: true}, wait); got != gapFactor*wait {
		t.Errorf("caught up: %v, want %v", got, gapFactor*wait)
	}
	if got := gapOver(struct{}{}, wait); got != gapFactor*wait {
		t.Errorf("no replay: %v, want %v", got, gapFactor*wait)
	}
}
