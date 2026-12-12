package collector

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// The clock of a replay never runs more than ten minutes of shown time past the oldest of the last readings of the topology and of the
// offsets, even when the topology is slow: no slice of ten minutes is left with no reading of either loop. The base clock is manual and the
// loops are played in turn, so nothing here depends on the real time.
func TestReplayStaysWithinTenMinutesOfEachLoop(t *testing.T) {
	t0 := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	base := clock.NewManual(t0)
	sc := clock.NewScaled(base, 72*time.Hour, 600)
	c := &Cluster{clk: sc}
	c.replayCap.start(sc.Now())
	var topoReads, offReads []time.Time
	topo := c.capped(&c.replayCap.topo, func(context.Context) { topoReads = append(topoReads, sc.Now()) })
	offs := c.capped(&c.replayCap.offsets, func(context.Context) { offReads = append(offReads, sc.Now()) })
	ctx := context.Background()

	prev := sc.Now()
	nextOffs, nextTopo := prev, prev
	for i := 0; i < 200000 && !sc.CaughtUp(); i++ {
		base.Advance(100 * time.Millisecond)
		now := sc.Now()
		if now.Before(prev) {
			t.Fatalf("the clock went back: %s then %s", prev, now)
		}
		prev = now
		if !now.Before(nextOffs) {
			offs(ctx)
			nextOffs = now.Add(15 * time.Second)
		}
		// The topology is slow: one turn in thirty steps of the base clock, whatever the shown time.
		if i%30 == 29 && !now.Before(nextTopo) {
			topo(ctx)
			nextTopo = now.Add(30 * time.Second)
		}
		oldest := c.replayCap.topo.end
		if e := c.replayCap.offsets.end; e.Before(oldest) {
			oldest = e
		}
		if got := sc.Now().Sub(oldest); got > replayAhead {
			t.Fatalf("step %d: the clock is %s past the oldest reading, over %s", i, got, replayAhead)
		}
		if got, want := sc.ShownAt(base.Now()), sc.Now(); !got.Equal(want) {
			t.Fatalf("step %d: ShownAt(base.Now()) = %s, Now() = %s", i, got, want)
		}
	}
	if !sc.CaughtUp() {
		t.Fatal("the replay never caught up: the ceiling holds it for good")
	}
	for name, reads := range map[string][]time.Time{"topology": topoReads, "offsets": offReads} {
		for i := 1; i < len(reads); i++ {
			if gap := reads[i].Sub(reads[i-1]); gap > 2*replayAhead {
				t.Errorf("%s: no reading over %s of shown time, between %s and %s", name, gap, reads[i-1], reads[i])
			}
		}
	}
}

// A loop whose clock is held at the ceiling finds the shown time of its last reading and waits: no second reading, no point twice.
func TestReplayLoopWaitsWhileTheClockIsHeld(t *testing.T) {
	t0 := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	base := clock.NewManual(t0)
	sc := clock.NewScaled(base, 72*time.Hour, 600)
	c := &Cluster{clk: sc}
	c.replayCap.start(sc.Now())
	n := 0
	offs := c.capped(&c.replayCap.offsets, func(context.Context) { n++ })
	ctx := context.Background()
	base.Advance(time.Second)
	offs(ctx)
	offs(ctx) // the clock has not moved
	if n != 1 {
		t.Errorf("%d readings at one shown time, want 1", n)
	}
}

// A clock without ceiling: the loop is the same function.
func TestReplayLoopWithoutCapIsUntouched(t *testing.T) {
	c := &Cluster{clk: clock.NewManual(time.Now())}
	n := 0
	f := c.capped(&c.replayCap.offsets, func(context.Context) { n++ })
	f(context.Background())
	f(context.Background())
	if n != 2 {
		t.Errorf("%d readings, want 2", n)
	}
}
