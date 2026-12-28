package collector

import (
	"context"
	"math"
	"testing"
	"time"
)

// consumeParts is a sample with the partitions of the group at the offsets given: a partition absent is not committed.
func (r *rewindRig) consumeParts(m map[int32]int64) {
	r.t.Helper()
	r.commits(m)
	r.coll.CollectOffsets(r.ctx)
	r.clk.Advance(15 * time.Second)
}

// settle is a group at a steady 30 msg/s on three partitions, over a full window.
func (r *rewindRig) settle(v int64) int64 {
	r.coll.CollectTopology(r.ctx)
	for range lagWindow {
		r.consume(v)
		v += perSample
	}
	return v
}

// The first commit of a partition is a position that appears, not messages read: a group at 30 msg/s whose fourth partition
// is committed for the first time at 5 000 000 still reads 30 msg/s.
func TestTheSpeedIgnoresTheFirstCommitOfAPartition(t *testing.T) {
	r := newRewindRig(t, nil)
	v := r.settle(200_000)
	r.wantSpeed("before")
	for range 4 {
		r.consumeParts(map[int32]int64{0: v, 1: v, 2: v, 3: 5_000_000})
		v += perSample
	}
	r.wantSpeed("after the first commit of a partition")
}

// A partition that is not answered at a sample, then is again, is not a jump of the speed.
func TestTheSpeedIgnoresAPartitionAbsentFromASample(t *testing.T) {
	r := newRewindRig(t, nil)
	v := r.settle(200_000)
	r.consumeParts(map[int32]int64{0: v, 1: v})
	v += perSample
	for range 8 {
		r.consume(v)
		v += perSample
	}
	got, unknown := r.speedOf()
	if unknown || got > 36 {
		t.Errorf("after a partition missed once: speed %.1f (unknown %v), want about 30 and no jump", got, unknown)
	}
}

// Positions that Koncierge moved forward (to the end) are not read: the jump leaves no trace in the speed.
func TestTheSpeedIgnoresAJumpForwardOfKoncierge(t *testing.T) {
	r := newRewindRig(t, nil)
	v := r.settle(200_000)
	r.coll.ForgetAdvances([]string{"app"})
	v += 3_000_000
	for range 6 {
		r.consume(v)
		v += perSample
	}
	got, unknown := r.speedOf()
	if unknown || math.Abs(got-30) > 3 {
		t.Errorf("after a jump forward written by Koncierge: speed %.1f (unknown %v), want 30", got, unknown)
	}
}

// A collection that stopped two hours has no speed for the sample that follows it, then the speed of what is measured since.
func TestTheSpeedIsNotTheMeanOfAHole(t *testing.T) {
	r := newRewindRig(t, nil)
	v := r.settle(200_000)
	r.clk.Advance(2 * time.Hour)
	v += 30 * 7200
	r.consume(v)
	if got, unknown := r.speedOf(); !unknown {
		t.Errorf("the sample after a hole of 2 h: speed %.1f, want unknown", got)
	}
	for range 5 {
		v += perSample
		r.consume(v)
	}
	r.wantSpeed("after the hole")
}

// A group that commits once a minute, at the speed it is produced, has a steady speed whatever the moment of the window.
func TestTheSpeedOfAGroupThatCommitsEveryMinuteIsSteady(t *testing.T) {
	r := newRewindRig(t, nil)
	r.coll.CollectTopology(r.ctx)
	v := int64(200_000)
	for i := range 3 * lagWindow {
		if i%4 == 0 {
			v += 4 * perSample
		}
		r.consume(v)
		if i >= lagWindow {
			r.wantSpeed("a commit every minute")
		}
	}
}

// A position that went back at a date is no standstill: the rate is not measured.
func TestAggregatesAtSayTheRateOfAGroupAfterAFallIsNotMeasured(t *testing.T) {
	r := newRig(t)
	t0 := start.Unix() / 300 * 300
	step := int64(StepAgg)
	for i, lag := range []int64{10, 10} {
		r.coll.aggGroupLag.Add("g|t", t0+int64(i)*step, lag)
	}
	r.coll.aggGroupCommit.Add("g|t", t0, 1000)
	r.coll.aggGroupCommit.Add("g|t", t0+step, 100)
	a, err := r.coll.AggregatesAt(context.Background(), (t0+2*step)*1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Lags) != 1 || !a.Lags[0].RateUnknown {
		t.Errorf("after a fall of the positions: %+v, want a rate not measured", a.Lags)
	}
}
