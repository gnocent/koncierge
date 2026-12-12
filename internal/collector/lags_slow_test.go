package collector

import (
	"context"
	"math/rand"
	"slices"
	"sync"
	"testing"
	"time"

	"koncierge/internal/source"
)

// slowSim is the simulator with a topic produced at a steady pace (noisy, as a real one is) and a group
// "app" that consumes more slowly and commits every 5 s: what a read sees is the position of its last commit.
type slowSim struct {
	source.Source
	mu            sync.Mutex
	end, commit   int64 // per partition
	produced, got float64
}

func (s *slowSim) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	o, err := s.Source.Offsets(ctx, topics, groups)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for p := range o.End["clickstream"] {
		o.End["clickstream"][p] = s.end
	}
	delete(o.Commits, "app")
	o.Commits["app"] = map[string]map[int32]int64{"clickstream": {0: s.commit, 1: s.commit, 2: s.commit}}
	return o, nil
}

// slowRun reads a group that consumes the share of what is produced that shareAt says at each reading, for `reads` readings, 15 s apart give or take
// 2 s, on one continuous clock: the commits fall every 5 s of that clock (never again from zero at a reading), and the
// readings fall at any phase of them. The producers' pace is never even. It gives the verdict at each reading.
func slowRun(t *testing.T, seed int64, shareAt func(read int) float64, reads int) []bool {
	t.Helper()
	r := newRig(t)
	src := &slowSim{Source: r.sim}
	r.coll = New(r.cfg, src, r.hist, Options{Clock: r.clk})
	r.coll.CollectTopology(r.ctx)
	rng := rand.New(rand.NewSource(seed))
	const produce = 100.0 // msg/s per partition
	var verdicts []bool
	sec, next := 0, 13+rng.Intn(5)
	for len(verdicts) < reads {
		src.mu.Lock()
		src.produced += produce * (0.6 + 0.8*rng.Float64())
		src.end = int64(src.produced)
		if sec%5 == 0 { // a commit: the position the consumer holds at that moment
			src.got += shareAt(len(verdicts)) * produce * 5 * (0.8 + 0.4*rng.Float64())
			src.commit = int64(src.got)
		}
		src.mu.Unlock()
		r.clk.Advance(time.Second)
		if sec++; sec < next {
			continue
		}
		next = sec + 13 + rng.Intn(5)
		r.coll.CollectOffsets(r.ctx)
		for _, l := range r.coll.Live().Lags {
			if l.Group == "app" && l.Topic == "clickstream" {
				verdicts = append(verdicts, l.Growing)
				break
			}
		}
	}
	return verdicts
}

// A group that reads a good part of what is produced has a lag that grows, and the verdict says so, from the moment it can
// and for as long as it lasts: the commits every 5 s and the readings every 15 s, which do not fall at the same phase, shake
// the lag by a few seconds of reading, not the verdict. 60 readings, six seeds, at 90 % and at 70 % of the production.
//
// T4.10: without the hysteresis of lagTrack.judge it blinked (at 90 %, slow in 192 of 312 readings after the 8th and 102 changes
// over the six seeds, with the noise below: production at 60 to 140 % of its pace each second, consumption at 80 to 120 % at each
// commit).
func TestTheSlowVerdictOfAGroupThatLagsDoesNotBlink(t *testing.T) {

	for _, share := range []float64{0.9, 0.7} {
		for seed := int64(1); seed <= 6; seed++ {
			verdicts := slowRun(t, seed, func(int) float64 { return share }, 60)
			first := slices.Index(verdicts, true)
			if first < 0 {
				t.Errorf("share %.1f seed %d: never slow: %v", share, seed, verdicts)
				continue
			}
			for i := first; i < len(verdicts); i++ {
				if !verdicts[i] {
					t.Errorf("share %.1f seed %d: slow at reading %d and no longer at %d: %v", share, seed, first, i, verdicts)
					break
				}
			}
			t.Logf("share %.1f seed %d: slow from reading %d", share, seed, first+1)
		}
	}
}

// A group that catches up stops being slow, within half a window: it reads 90 % of what is produced for 30 readings, then
// 150 %. Its verdict falls at the latest 14 readings (lagWindow / 2 + 2) after it began to catch up, and stays fallen.
func TestTheSlowVerdictFallsWhenTheGroupCatchesUp(t *testing.T) {
	const catchUp, bound = 30, lagWindow/2 + 2
	for seed := int64(1); seed <= 6; seed++ {
		verdicts := slowRun(t, seed, func(read int) float64 {
			if read < catchUp {
				return 0.9
			}
			return 1.5
		}, catchUp+40)
		if !verdicts[catchUp-1] {
			t.Errorf("seed %d: not slow when it catches up: %v", seed, verdicts)
			continue
		}
		fell := slices.Index(verdicts[catchUp:], false)
		if fell < 0 || fell >= bound {
			t.Errorf("seed %d: still slow %d readings after it began to catch up (bound %d): %v", seed, fell, bound, verdicts[catchUp:])
			continue
		}
		if slices.Contains(verdicts[catchUp+fell:], true) {
			t.Errorf("seed %d: slow again after it fell at %d: %v", seed, fell, verdicts[catchUp:])
		}
	}
}
