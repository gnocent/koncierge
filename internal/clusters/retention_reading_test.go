package clusters

import (
	"math"
	"testing"
	"time"
)

// readAgainAfter reads the cluster again d later, within the same minute: the view is at that date, and the
// series of the minute (one point a minute) keep the reading of the minute before.
func (r *rig) readAgainAfter(d time.Duration) {
	r.t.Helper()
	r.clk.Advance(d)
	r.c.coll.CollectTopology(r.ctx)
	r.c.coll.CollectOffsets(r.ctx)
}

// The last point of a series is the one of the last minute, taken up to a minute before the view: the hour of
// a catch counts from that reading (where the trends stand), not from the view. Counted from the view, the
// answer is late by the age of the reading: up to a minute, a mean of half a minute, found on a real Kafka
// (recette/retention_test.go), where the hour announced was 10 s to 69 s later than the real one.
func TestTheHourOfTheCatchCountsFromTheLastReadingNotFromTheView(t *testing.T) {
	r, to := retRig(t, 1, false)
	last := to / 60 * 60 // the slot of the reading of the rig
	r.seedRetention("rt", "rg", 0, to-24*3600, last, retDanger)
	r.readAgainAfter(45 * time.Second)
	it := r.retention(retRoute).Items[0]
	// At the date of the reading, the start is 9,000 messages short of the position and gains 5 a second.
	want := (last + 1800) * 1000
	if it.Zone != "danger" || math.Abs(float64(it.OverrunAt-want)) > 5_000 {
		t.Errorf("noproj %q nooverrun %v zone %q, the catch announced at %d, expected %d (read 45 s before the view): off by %d ms", it.NoProjection, it.NoOverrun, it.Zone, it.OverrunAt, want, it.OverrunAt-want)
	}
	if it.Eta != it.OverrunAt {
		t.Errorf("eta %d, overrun_at %d", it.Eta, it.OverrunAt)
	}
}

// The date of a catch that has happened is interpolated between the readings that stand on each side of it, at
// the date of each, not at the end of their steps.
func TestTheDateOfAnOverrunCountsFromTheReadings(t *testing.T) {
	r, to := retRig(t, 1, false)
	last := to / 60 * 60
	r.seedRetention("rt", "rg", 0, to-24*3600, last, retOverrun)
	r.readAgainAfter(45 * time.Second)
	it := r.retention(retRoute).Items[0]
	// Caught 2,000 s before the date of the last reading (10,000 messages at 5 a second).
	want := (last - 2000) * 1000
	if it.Zone != "overrun" || it.Lost != 10_000 || math.Abs(float64(it.OverrunAt-want)) > 5_000 {
		t.Errorf("zone %q lost %d, the catch dated %d, expected %d: off by %d ms", it.Zone, it.Lost, it.OverrunAt, want, it.OverrunAt-want)
	}
}
