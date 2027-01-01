package clusters

import (
	"fmt"
	"math"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/series"
	"koncierge/internal/source"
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

// afterAStop seeds a partition whose group is lost 420 s after the last reading (the start gains 5 a second on a
// position that moves by `read`), with a hole of `hole` seconds ending m minutes before the last reading: Koncierge
// was stopped. The first reading after the hole was taken 55 s after the date of its minute.
func (r *rig) afterAStop(to int64, m, hole, read int64) (last int64) {
	return r.afterAStopFrom(to, m, hole, read, read)
}

// afterAStopFrom is afterAStop for a position that moves by `before` a second up to the stop and by `read` after it.
func (r *rig) afterAStopFrom(to int64, m, hole, before, read int64) (last int64) {
	r.t.Helper()
	last = to / 60 * 60
	restart := last - m*60
	stop := restart - hole
	line := func(x0, rate, after int64) func(t int64) int64 {
		return func(t int64) int64 {
			if t > stop && t < restart {
				return series.Missing
			}
			if t <= stop {
				return x0 + rate*(t-last)
			}
			at := x0 + rate*(stop-last) + after*(t-stop)
			if t == restart {
				at += after * 55
			}
			return at
		}
	}
	from := to - 24*3600
	r.seedRetentionSeries(collector.KindStart, source.PartitionKey("rt", 0), from, last, line(1_000_000, 5, 5))
	r.seedRetentionSeries(collector.KindEnd, source.PartitionKey("rt", 0), from, last, line(1_500_000, 5, 5))
	r.seedRetentionSeries(collector.KindCommit, source.CommitKey("rg", "rt", 0), from, last, line(1_000_420, before, read))
	return last
}

// After a stop of Koncierge the points of the last hour all date from the restart, and the first carries the date of
// its minute though it was read up to a minute later: the line of a few minutes is bent, and the loss was announced
// too soon. It is believed from a quarter of an hour, without that first point.
func TestAfterALongStopTheShortLineOfTheReadingIsNotBelieved(t *testing.T) {
	check := func(t *testing.T, m, hole int64) {
		r, to := retRig(t, 1, false)
		last := r.afterAStop(to, m, hole, 4)
		r.readAgainAfter(45 * time.Second)
		it := r.retention(retRoute).Items[0]
		want := (last + 420) * 1000
		if it.Zone != "danger" || math.Abs(float64(it.OverrunAt-want)) > 5_000 {
			t.Errorf("m=%d hole=%d: zone %q, the loss announced at %d, expected %d: off by %d ms", m, hole, it.Zone, it.OverrunAt, want, it.OverrunAt-want)
		}
	}
	for _, m := range []int64{5, 10, 15, 25} {
		t.Run(fmt.Sprintf("hour_%d", m), func(t *testing.T) { check(t, m, 70*60) })
	}
	for _, m := range []int64{15, 20, 25} {
		t.Run(fmt.Sprintf("short_%d", m), func(t *testing.T) { check(t, m, 45*60) })
	}
	t.Run("not_reading", func(t *testing.T) {
		r, to := retRig(t, 1, false)
		// 4 a second up to the stop, none after it: the speed of the day is not 0, only the slope of the hour is
		r.afterAStopFrom(to, 25, 70*60, 4, 0)
		r.readAgainAfter(45 * time.Second)
		it := r.retention(retRoute).Items[0]
		if it.ReadRate == nil || math.Abs(*it.ReadRate) > 1 {
			t.Errorf("read rate %v, expected 0", it.ReadRate)
		}
	})
}
