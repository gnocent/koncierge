package collector

import (
	"math"
	"testing"
	"time"
)

// An action reads the cluster again at once, so that readings come a few seconds after another one, sometimes a dozen in a row. What follows
// holds the speeds of the topic, of the group and of their partitions to those of the regular readings.

// steady is a topic of three partitions, each written and read at 20 msg/s, whose readings the test takes when it wants.
type steady struct {
	*rewindRig
	sim   *scriptedSim
	t0    time.Time
	batch time.Duration // > 0: written and read in one go every batch
	jump  int64         // what Koncierge wrote forward on partition 0
	stop  time.Duration // > 0: the group reads nothing after it
	mute  bool          // the positions of the group do not come
}

func newSteady(t *testing.T) *steady {
	t.Helper()
	r := newRewindRig(t, nil)
	sim := &scriptedSim{rewindSim: r.src, ends: map[int32]int64{}}
	r.coll.src = sim
	r.coll.CollectTopology(r.ctx)
	return &steady{rewindRig: r, sim: sim, t0: r.clk.Now()}
}

func (s *steady) read() {
	d := s.clk.Now().Sub(s.t0)
	if s.batch > 0 {
		d = d.Truncate(s.batch)
	}
	n := int64(20 * d.Seconds())
	s.sim.endMu.Lock()
	s.sim.ends = map[int32]int64{0: 9_000_000 + n, 1: 9_000_000 + n, 2: 9_000_000 + n}
	s.sim.endMu.Unlock()
	if s.stop > 0 {
		n = int64(20 * min(d, s.stop).Seconds())
	}
	s.commits(map[int32]int64{0: 900_000 + n + s.jump, 1: 1_900_000 + n, 2: 2_900_000 + n})
	s.sim.mute = s.mute
	s.coll.CollectOffsets(s.ctx)
}

// every takes n readings, each a while after the one before.
func (s *steady) every(n int, d time.Duration, check func(k int)) {
	for k := range n {
		s.clk.Advance(d)
		s.read()
		if check != nil {
			check(k)
		}
	}
}

type speeds struct {
	topic, parts, group, pairs     float64
	topicOK, partsOK, gOK, pairsOK bool
}

func (s *steady) speeds() speeds {
	snap, live := s.coll.Latest(), s.coll.Live()
	v := speeds{topic: live.Rates["clickstream"], topicOK: !live.RateUnknown["clickstream"], partsOK: true, pairsOK: true}
	for p := range int32(3) {
		e, ok := snap.Rate("clickstream", p)
		v.parts, v.partsOK = v.parts+e, v.partsOK && ok
		c, ok := snap.ConsumeRate("app", "clickstream", p)
		v.pairs, v.pairsOK = v.pairs+c, v.pairsOK && ok
	}
	for _, l := range live.Lags {
		if l.Group == "app" && l.Topic == "clickstream" {
			v.group, v.gOK = l.Rate, !l.RateUnknown
		}
	}
	return v
}

// holds60 checks that the four speeds are measured, and 60 msg/s within one.
func (s *steady) holds60(t *testing.T, when string) {
	t.Helper()
	v := s.speeds()
	for _, x := range []struct {
		name string
		rate float64
		ok   bool
	}{{"the topic", v.topic, v.topicOK}, {"its partitions", v.parts, v.partsOK}, {"the group", v.group, v.gOK}, {"the partitions it reads", v.pairs, v.pairsOK}} {
		if !x.ok || math.Abs(x.rate-60) > 1 {
			t.Errorf("%s, at %s: %s: %.2f msg/s (measured: %v), want 60", when, s.clk.Now().Sub(s.t0), x.name, x.rate, x.ok)
		}
	}
}

// holds60Group is holds60 for the group alone.
func (s *steady) holds60Group(t *testing.T) {
	t.Helper()
	if v := s.speeds(); !v.gOK || math.Abs(v.group-60) > 1 {
		t.Errorf("the group: %.2f msg/s (measured: %v), want 60", v.group, v.gOK)
	}
}

func TestASeriesOfActionsLeavesTheSpeedsRight(t *testing.T) {
	const regular = 15 * time.Second
	t.Run("in the middle of the regular readings", func(t *testing.T) {
		s := newSteady(t)
		s.read()
		s.every(6, regular, nil)
		s.holds60(t, "before")
		s.every(12, time.Second, func(int) { s.holds60(t, "during") })
		s.every(30, regular, func(int) { s.holds60(t, "after") })
	})
	t.Run("from the first reading", func(t *testing.T) {
		s := newSteady(t)
		s.read()
		s.every(11, time.Second, nil)
		s.every(30, regular, func(int) { s.holds60(t, "after") })
	})
	t.Run("for minutes", func(t *testing.T) {
		s := newSteady(t)
		s.read()
		s.every(6, regular, nil)
		s.every(150, time.Second, func(int) { s.holds60(t, "during") })
		s.every(30, regular, func(int) { s.holds60(t, "after") })
	})
}

// The readings of a series of actions do not push the regular ones out of the window: a topic written once a minute does not stand still.
func TestATopicWrittenOnceAMinuteKeepsItsSpeedThroughASeriesOfActions(t *testing.T) {
	s := newSteady(t)
	s.batch = time.Minute
	s.read()
	s.every(24, 15*time.Second, nil)
	check := func(int) {
		v := s.speeds()
		if !v.topicOK || math.Abs(v.topic-60) > 15 || !v.gOK || math.Abs(v.group-60) > 15 {
			t.Errorf("at %s: the topic %.1f msg/s, the group %.1f, want about 60", s.clk.Now().Sub(s.t0), v.topic, v.group)
		}
	}
	check(0)
	s.every(40, 500*time.Millisecond, check)
}

// What came in a fraction of a second is not a speed: two readings as close as that say nothing.
func TestTwoReadingsAFractionOfASecondApartMakeNoSpeed(t *testing.T) {
	s := newSteady(t)
	s.read()
	s.t0 = s.t0.Add(-20 * time.Second) // 400 messages at once on each partition
	s.every(1, 200*time.Millisecond, nil)
	if v := s.speeds(); v.topicOK || v.partsOK || v.gOK || v.pairsOK {
		t.Errorf("200 ms after the first reading: %+v, want nothing measured", v)
	}
	s.every(1, 15*time.Second, nil)
	if v := s.speeds(); !v.topicOK || !v.gOK {
		t.Errorf("15 s later: %+v, want the topic and the group measured", v)
	}
}

// Koncierge writes the positions of a group forward, then reads the cluster again at once: the reading falls a few seconds after the regular
// one. Neither the group nor its partitions read the jump.
func TestAJumpWrittenJustAfterARegularReadingIsNotRead(t *testing.T) {
	for _, after := range []time.Duration{time.Second, 4 * time.Second, 11 * time.Second} {
		s := newSteady(t)
		s.read()
		s.every(24, 15*time.Second, nil)
		s.clk.Advance(after)
		s.coll.ForgetAdvances([]string{"app"})
		s.jump = 5_000_000
		s.read()
		check := func(k int) {
			v := s.speeds()
			if v.group > 61 || v.pairs > 61 {
				t.Errorf("%s after a regular reading, %d readings later: the group %.1f msg/s, its partitions %.1f: the jump shows", after, k, v.group, v.pairs)
			}
			if v.group < 50 || v.pairs < 50 {
				t.Errorf("%s after a regular reading, %d readings later: the group %.1f msg/s, its partitions %.1f, want about 60", after, k, v.group, v.pairs)
			}
		}
		check(0)
		s.clk.Advance(15*time.Second - after)
		s.read()
		check(1)
		s.every(28, 15*time.Second, func(k int) { check(k + 2) })
	}
}

// The jump falls in the step of a reading that had messages: what was read there is not told from the jump. The partitions are then measured
// on the other steps, and one that moved in that step only is not said to stand still.
func TestAStepThatHoldsReadsAndAJumpIsLeftOut(t *testing.T) {
	pair := func(s *steady, p int32) (float64, bool) {
		snap := s.coll.Latest()
		return snap.ConsumeRate("app", "clickstream", p)
	}
	jump := func(s *steady) {
		s.clk.Advance(4 * time.Second)
		s.coll.ForgetAdvances([]string{"app"})
		s.jump = 5_000_000
		s.read()
	}
	t.Run("the first messages of the window", func(t *testing.T) {
		s := newSteady(t)
		s.read()
		s.every(1, 15*time.Second, nil)
		jump(s)
		for p := range int32(3) {
			if v, ok := pair(s, p); ok {
				t.Errorf("partition %d: %.1f msg/s, want not measured: its messages came with the jump", p, v)
			}
		}
		s.every(3, 15*time.Second, nil)
		if v := s.speeds(); !v.pairsOK || v.pairs < 30 || v.pairs > 61 {
			t.Errorf("three readings later: %.1f msg/s (measured: %v)", v.pairs, v.pairsOK)
		}
	})
	t.Run("the only commit of the window", func(t *testing.T) {
		s := newSteady(t)
		s.batch = 4 * time.Minute
		s.read()
		s.every(16, 15*time.Second, nil) // the batch of the fourth minute has just been read
		jump(s)
		s.clk.Advance(11 * time.Second)
		s.read()
		for p := range int32(3) {
			if v, ok := pair(s, p); ok {
				t.Errorf("partition %d: %.1f msg/s, want not measured: its only messages came with the jump", p, v)
			}
		}
	})
	t.Run("a group that is stopped", func(t *testing.T) {
		s := newSteady(t)
		s.stop = time.Second
		s.read()
		s.every(24, 15*time.Second, nil)
		jump(s)
		s.every(4, 15*time.Second, func(k int) {
			for p := range int32(3) {
				if v, ok := pair(s, p); !ok || v != 0 {
					t.Errorf("reading %d, partition %d: %.1f msg/s (measured: %v), want 0: nobody reads", k, p, v, ok)
				}
			}
		})
	})
}

// A group whose positions went back, then stand still, keeps the reading of the rewind for as long as it lasts: not one mark for each step since.
func TestAGroupThatStandsStillAfterARewindKeepsNoMoreMarksThanTheOthers(t *testing.T) {
	s := newSteady(t)
	s.read()
	s.every(24, 15*time.Second, nil)
	s.stop, s.jump = s.clk.Now().Sub(s.t0), -5_000
	s.every(300, 15*time.Second, nil)
	tr := s.coll.lags["app|clickstream"]
	if !tr.still || len(tr.marked) > len(s.coll.paceMarks) {
		t.Errorf("still: %v, %d marks, the book holds %d", tr.still, len(tr.marked), len(s.coll.paceMarks))
	}
	if v := s.speeds(); !v.gOK || v.group != 0 || !v.pairsOK || v.pairs != 0 {
		t.Errorf("the group %.1f msg/s (measured: %v), its partitions %.1f (%v), want 0", v.group, v.gOK, v.pairs, v.pairsOK)
	}
}

// The clock of the server goes back: the speeds of the topic and of the group start again from that reading, and are there at the next one.
// Those of the partitions come from the series, which take nothing until the clock has caught up: they are not known until then. None of
// them is ever wrong, neither while the clock is late nor when it passes the date it had.
func TestTheSpeedsStartAgainWhenTheClockGoesBack(t *testing.T) {
	const regular = 15 * time.Second
	for _, back := range []time.Duration{500 * time.Millisecond, time.Minute, time.Hour} {
		s := newSteady(t)
		s.read()
		s.every(24, regular, nil)
		s.sim.back = back
		s.read()
		late := int(back / regular)
		s.every(late+30, regular, func(k int) {
			v := s.speeds()
			if !v.topicOK || math.Abs(v.topic-60) > 1 || !v.gOK || math.Abs(v.group-60) > 1 {
				t.Errorf("%s back, reading %d: the topic %.1f msg/s (%v), the group %.1f (%v), want 60", back, k, v.topic, v.topicOK, v.group, v.gOK)
			}
			if v.partsOK && math.Abs(v.parts-60) > 1 || v.pairsOK && math.Abs(v.pairs-60) > 1 {
				t.Errorf("%s back, reading %d: the partitions of the topic %.1f msg/s, those of the group %.1f, want 60", back, k, v.parts, v.pairs)
			}
			if k > late+1 && !(v.partsOK && v.pairsOK) {
				t.Errorf("%s back, reading %d: the partitions are not measured", back, k)
			}
		})
		if tr := s.coll.lags["app|clickstream"]; len(tr.lags) != lagWindow {
			t.Errorf("%s back: the verdict on the lag has %d samples, want %d", back, len(tr.lags), lagWindow)
		}
	}
}

// A reading without the group, while the clock is late: what it had read by then is not counted again at the next one.
func TestAGroupMissedWhileTheClockIsLateIsNotCountedTwice(t *testing.T) {
	const regular = 15 * time.Second
	s := newSteady(t)
	s.read()
	s.every(24, regular, nil)
	s.sim.back = time.Hour
	s.every(120, regular, nil)
	s.mute = true
	s.every(1, regular, nil)
	s.mute = false
	s.every(30, regular, func(k int) {
		if v := s.speeds(); v.gOK && v.group > 61 {
			t.Errorf("reading %d after the one missed: %.1f msg/s, want 60 at most", k, v.group)
		}
	})
	s.holds60Group(t)
}

// A collection that slows down reads every few minutes: what is known over seconds or minutes stays known.
func TestASlowerCollectionKeepsTheSpeedsKnown(t *testing.T) {
	const slow = 300_000 // the wait in force, ms
	var few, burst []counter
	for k := range int64(3) {
		few = append(few, counter{k * 15_000, k * 1500})
	}
	for k := range int64(25) {
		burst = append(burst, counter{k * 15_000, max(0, k-16) * 1500})
	}
	for name, points := range map[string][]counter{"three readings": few, "silent for four minutes, then written": burst} {
		if p := counterPace(points, slow); !p.known || p.rough || math.Abs(p.rate-100) > 1 {
			t.Errorf("%s: %+v, want 100 msg/s measured", name, p)
		}
	}
}
