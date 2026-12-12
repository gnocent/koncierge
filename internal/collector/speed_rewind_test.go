package collector

import (
	"fmt"
	"math"
	"testing"
	"time"
)

// perSample is what the consumer of these tests reads between two samples (15 s) on each of the three
// partitions: 150 × 3 / 15 s = 30 msg/s.
const perSample = 150

// consume is a sample of the offsets with the three partitions of the group committed at v.
func (r *rewindRig) consume(v int64) {
	r.t.Helper()
	r.commits(map[int32]int64{0: v, 1: v, 2: v})
	r.coll.CollectOffsets(r.ctx)
	r.clk.Advance(15 * time.Second)
}

// speedOf is the speed of consumption of the group "app" on clickstream, and whether it is unknown.
func (r *rewindRig) speedOf() (float64, bool) {
	r.t.Helper()
	for _, l := range r.coll.Live().Lags {
		if l.Group == "app" && l.Topic == "clickstream" {
			return l.Rate, l.RateUnknown
		}
	}
	r.t.Fatal("the pair app / clickstream is not followed")
	return 0, false
}

// wantSpeed fails when the speed is not 30 msg/s within 10 %.
func (r *rewindRig) wantSpeed(when string) {
	r.t.Helper()
	got, unknown := r.speedOf()
	if unknown || math.Abs(got-30) > 3 {
		r.t.Errorf("%s: speed %.1f (unknown %v), want 30 ± 10 %%", when, got, unknown)
	}
}

// A rewind of the positions starts the speed again: what came before the rewind does not count, so
// that the speed is not mixed of the before and the after (it was 0 until the sum had come back to its
// old value, then 3 to 10 msg/s for 30 real ones, over the whole window of 24 samples, the essai E3).
func TestTheSpeedStartsAgainAfterARewind(t *testing.T) {
	for _, tc := range []struct {
		name string
		back int64 // what the reset takes off each partition
	}{
		{"deep reset", 100_000},
		{"shallow reset, soon passed again", 1_500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRewindRig(t, nil)
			r.coll.CollectTopology(r.ctx)
			v := int64(200_000)
			for range 12 {
				r.consume(v)
				v += perSample
			}
			r.wantSpeed("before the rewind")
			v -= tc.back
			r.consume(v) // the first sample after the reset: one sample, no speed to say
			if _, unknown := r.speedOf(); !unknown {
				t.Error("the speed is told from a single sample after the rewind")
			}
			for i := range 14 {
				v += perSample
				r.consume(v)
				r.wantSpeed(fmt.Sprintf("sample %d after the rewind", i+1))
			}
		})
	}
}

// Without a rewind nothing changes: the speed is unknown for the first sample, then the speed of the
// window; a consumer that stands still has a speed of 0, known; a window that is full slides.
func TestTheSpeedWithoutARewindIsTheSameAsBefore(t *testing.T) {
	r := newRewindRig(t, nil)
	r.coll.CollectTopology(r.ctx)
	v := int64(1000)
	r.consume(v)
	if _, unknown := r.speedOf(); !unknown {
		t.Error("the speed is told from a single sample")
	}
	for i := range lagWindow + 6 {
		v += perSample
		r.consume(v)
		r.wantSpeed(fmt.Sprintf("sample %d", i+2))
	}
	// A commit that repeats an offset is no rewind: the window is kept, it measures the pause.
	for range 3 {
		r.consume(v)
	}
	got, unknown := r.speedOf()
	if unknown || got <= 0 || got >= 30 {
		t.Errorf("a pause of 3 samples on a window of %d: speed %.1f (unknown %v), want between 0 and 30", lagWindow, got, unknown)
	}
	for range lagWindow + 1 {
		r.consume(v)
	}
	if got, unknown := r.speedOf(); unknown || got != 0 {
		t.Errorf("a consumer that stands still: speed %v (unknown %v), want 0", got, unknown)
	}
}

// A rewind that Koncierge wrote (ForgetAdvances is told after its write) starts the speed again as
// well.
func TestTheSpeedStartsAgainAfterARewindOfKoncierge(t *testing.T) {
	r := newRewindRig(t, nil)
	r.coll.CollectTopology(r.ctx)
	v := int64(200_000)
	for range 12 {
		r.consume(v)
		v += perSample
	}
	r.coll.ForgetAdvances([]string{"app"})
	v = 1000
	r.consume(v)
	for i := range 6 {
		v += perSample
		r.consume(v)
		r.wantSpeed(fmt.Sprintf("sample %d after the reset of Koncierge", i+1))
	}
}
