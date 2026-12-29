package collector

import (
	"context"
	"fmt"
	"maps"
	"math"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"koncierge/internal/series"
	"koncierge/internal/source"
)

// scriptedSim gives clickstream the end offsets that the test says at each reading, over rewindSim (which gives the
// group "app" its commits).
type scriptedSim struct {
	*rewindSim
	endMu sync.Mutex
	ends  map[int32]int64
	back  time.Duration // the clock that dates the readings went back by this
	mute  bool          // the coordinator of the group app does not answer
}

func (s *scriptedSim) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	o, err := s.rewindSim.Offsets(ctx, topics, groups)
	if err != nil {
		return nil, err
	}
	s.endMu.Lock()
	defer s.endMu.Unlock()
	o.End["clickstream"] = maps.Clone(s.ends)
	for _, at := range []*int64{&o.At, &o.Began, &o.Done} {
		*at -= s.back.Milliseconds()
	}
	if s.mute {
		delete(o.Commits, "app")
		o.GroupErrors = map[string]string{"app": "coordinator not available"}
	}
	return o, nil
}

// The speeds of the partitions add up to the speed of the topic, and to that of the group on it, that Live gives, whatever
// the moment of the window: a production by batches every minute and a group that commits every minute, the partitions
// out of step (the two last readings gave 0 a reading in four, and a third too much the three others).
func TestThePartitionsAddUpToTheSpeedOfTheTopicAndOfTheGroup(t *testing.T) {
	r := newRewindRig(t, nil)
	sim := &scriptedSim{rewindSim: r.src, ends: map[int32]int64{}}
	r.coll.src = sim
	r.coll.CollectTopology(r.ctx)
	parts := []int32{0, 1, 2}
	ends := map[int32]int64{0: 1_000_000, 1: 2_000_000, 2: 3_000_000}
	commits := map[int32]int64{0: 900_000, 1: 1_900_000, 2: 2_900_000}
	for k := 0; k < 80; k++ {
		for _, p := range parts {
			// 20 msg/s on each partition in all, written by batches every 60 s, the batches 20 s apart from one partition to the next.
			if (k+int(p)*4/3)%4 == 0 {
				ends[p] += 1200
			}
			// Read every minute, 20 s apart as well.
			if (k+int(p)*3)%4 == 1 {
				commits[p] += 1200
			}
		}
		sim.endMu.Lock()
		sim.ends = maps.Clone(ends)
		sim.endMu.Unlock()
		r.commits(maps.Clone(commits))
		r.coll.CollectOffsets(r.ctx)
		if k >= 30 {
			snap := r.coll.Latest()
			live := r.coll.Live()
			var sumEnd, sumRead float64
			for _, p := range parts {
				e, ok := snap.Rate("clickstream", p)
				if !ok {
					t.Fatalf("reading %d: no rate of partition %d", k, p)
				}
				sumEnd += e
				c, ok := snap.ConsumeRate("app", "clickstream", p)
				if !ok {
					t.Fatalf("reading %d: no consume rate of partition %d", k, p)
				}
				sumRead += c
			}
			var read float64
			for _, l := range live.Lags {
				if l.Group == "app" && l.Topic == "clickstream" {
					read = l.Rate
				}
			}
			if math.Abs(sumEnd-live.Rates["clickstream"]) > 1e-6 {
				t.Errorf("reading %d: the partitions produce %.6f msg/s, the topic %.6f", k, sumEnd, live.Rates["clickstream"])
			}
			if math.Abs(sumRead-read) > 1e-6 {
				t.Errorf("reading %d: the partitions are read at %.6f msg/s, the group %.6f", k, sumRead, read)
			}
		}
		r.clk.Advance(15 * time.Second)
	}
}

// bigBook is the book of a cluster of 2 000 topics of 50 partitions (100 000 partitions) and of 50 groups that read 40
// topics each, over a full window of readings, with nothing but the series in memory.
func bigBook(b *testing.B) (*paceBook, []string, []string) {
	b.Helper()
	c := &Cluster{fineEnd: series.NewBuffer(StepFine, spanHour), fineCommit: series.NewBuffer(StepFine, spanHour)}
	off := &source.OffsetsSample{End: map[string]map[int32]int64{}, Commits: map[string]map[string]map[int32]int64{}}
	var marks []paceMark
	for j := range lagWindow {
		at := int64(1_700_000_000_000) + int64(j)*15_000
		marks = append(marks, paceMark{at: at, slot: at / 1000})
	}
	var topics, groups []string
	for t := range 2000 {
		topic := fmt.Sprintf("topic-%04d", t)
		topics = append(topics, topic)
		off.End[topic] = map[int32]int64{}
		for p := range int32(50) {
			off.End[topic][p] = 1
			for j, m := range marks {
				c.fineEnd.Add(source.PartitionKey(topic, p), m.slot, int64(1_000_000+j*100*(1+int(p)%3)))
			}
		}
	}
	for g := range 50 {
		group := fmt.Sprintf("group-%02d", g)
		groups = append(groups, group)
		off.Commits[group] = map[string]map[int32]int64{}
		for k := range 40 {
			topic := topics[(g*40+k)%len(topics)]
			off.Commits[group][topic] = off.End[topic]
			for p := range int32(50) {
				for j, m := range marks {
					c.fineCommit.Add(source.CommitKey(group, topic, p), m.slot, int64(900_000+j*90*(1+int(p)%3)))
				}
			}
		}
	}
	bk := &paceBook{c: c, off: off, marks: marks, ready: make(chan struct{}), topics: map[string]*paceSet{}, pairs: map[[2]string]*paceSet{}}
	bk.open()
	return bk, topics, groups
}

// BenchmarkPaceBook is the cost of the first request of the speeds of the whole cluster (every topic, every pair of a group
// and a topic it reads), and of the next ones, which read what the book kept.
func BenchmarkPaceBook(b *testing.B) {
	bk, topics, groups := bigBook(b)
	all := func(bk *paceBook) {
		for _, t := range topics {
			bk.topic(t)
		}
		for _, g := range groups {
			for t := range bk.off.Commits[g] {
				bk.pair(g, t)
			}
		}
	}
	b.Run("first", func(b *testing.B) {
		for range b.N {
			b.StopTimer()
			fresh := &paceBook{c: bk.c, off: bk.off, marks: bk.marks, ready: bk.ready, topics: map[string]*paceSet{}, pairs: map[[2]string]*paceSet{}}
			b.StartTimer()
			all(fresh)
		}
	})
	b.Run("next", func(b *testing.B) {
		all(bk)
		b.ResetTimer()
		for range b.N {
			all(bk)
		}
	})
}

// A book that was never opened (a reading whose feed did not end) does not hold a request for ever.
func TestABookThatWasNeverOpenedDoesNotHoldARequest(t *testing.T) {
	r := newRewindRig(t, nil)
	r.coll.CollectTopology(r.ctx)
	r.coll.CollectOffsets(r.ctx)
	snap := r.coll.Latest()
	// The clock of the bubble jumps over the waits: paceWait stays as it is, a book that an earlier test left measuring may be reading
	// it. A request that is never answered is a deadlock of the bubble, which fails the test.
	synctest.Test(t, func(t *testing.T) {
		snap.paces = &paceBook{c: r.coll, off: snap.Offsets, marks: []paceMark{{at: snap.Offsets.At}}, ready: make(chan struct{}),
			topics: map[string]*paceSet{}, pairs: map[[2]string]*paceSet{}}
		began := time.Now()
		snap.Rate("clickstream", 0)
		snap.ConsumeRate("app", "clickstream", 0)
		if held := time.Since(began); held > 2*paceWait {
			t.Fatalf("two requests for a speed waited %s for a book that is never opened, %s at most", held, 2*paceWait)
		}
	})
}

// A jump that Koncierge wrote is no reading, for the partitions as for the group: they add up to what Live gives and none of
// the two shows the jump.
func TestAJumpWrittenByKonciergeIsNotReadByThePartitionsEither(t *testing.T) {
	r := newRewindRig(t, nil)
	r.coll.CollectTopology(r.ctx)
	commits := map[int32]int64{0: 900_000, 1: 1_900_000, 2: 2_900_000}
	for k := 0; k < 70; k++ {
		for p := range commits {
			commits[p] += 300
		}
		if k == 40 {
			r.coll.ForgetAdvances([]string{"app"})
			commits[0] += 5_000_000
		}
		r.commits(maps.Clone(commits))
		r.coll.CollectOffsets(r.ctx)
		if k >= 30 {
			snap, live := r.coll.Latest(), r.coll.Live()
			var sum, read float64
			for p := range commits {
				c, ok := snap.ConsumeRate("app", "clickstream", p)
				if !ok {
					t.Fatalf("reading %d: no consume rate of partition %d", k, p)
				}
				sum += c
			}
			for _, l := range live.Lags {
				if l.Group == "app" && l.Topic == "clickstream" {
					read = l.Rate
				}
			}
			if math.Abs(sum-read) > 1e-6 {
				t.Errorf("reading %d: the partitions are read at %.3f msg/s, the group at %.3f", k, sum, read)
			}
			if sum > 1000 || read > 1000 {
				t.Errorf("reading %d: the jump shows: partitions %.3f msg/s, group %.3f (60 expected)", k, sum, read)
			}
		}
		r.clk.Advance(15 * time.Second)
	}
}

// The partitions still add up to the speed of the topic and of the group in the minutes that follow the change of hour,
// before and after the write of the blocks of the slice that closed: the window then runs over the two slices, and the
// partitions are measured over the readings of both (a topic that is written once a minute is wrong by 15 to 25 % on a few).
func TestThePartitionsAddUpAfterTheHourAndTheWriteOfTheBlocks(t *testing.T) {
	for _, mode := range []string{"regular", "batched"} {
		t.Run(mode, func(t *testing.T) {
			r := newRewindRig(t, nil)
			sim := &scriptedSim{rewindSim: r.src, ends: map[int32]int64{}}
			r.coll.src = sim
			r.coll.CollectTopology(r.ctx)
			ends := map[int32]int64{0: 1_000_000, 1: 2_000_000, 2: 3_000_000}
			commits := map[int32]int64{0: 900_000, 1: 1_900_000, 2: 2_900_000}
			// The clock stops 10 minutes before the next hour.
			now := r.clk.Now()
			r.clk.Advance(now.Truncate(time.Hour).Add(time.Hour).Add(-10 * time.Minute).Sub(now))
			hour := r.clk.Now().Truncate(time.Hour).Add(time.Hour)
			flushed := false
			for k := 0; k < 100; k++ {
				for p := int32(0); p < 3; p++ {
					if mode == "regular" || (k+int(p)*4/3)%4 == 0 {
						ends[p] += map[string]int64{"regular": 300, "batched": 1200}[mode]
					}
					if mode == "regular" || (k+int(p)*3)%4 == 1 {
						commits[p] += map[string]int64{"regular": 300, "batched": 1200}[mode]
					}
				}
				sim.endMu.Lock()
				sim.ends = maps.Clone(ends)
				sim.endMu.Unlock()
				r.commits(maps.Clone(commits))
				r.coll.CollectOffsets(r.ctx)
				if !flushed && !r.clk.Now().Before(hour) {
					r.coll.flush(r.ctx)
					flushed = true
				}
				if flushed && r.clk.Now().Before(hour.Add(8*time.Minute)) {
					snap := r.coll.Latest()
					live := r.coll.Live()
					var sumEnd, sumRead, read float64
					for p := int32(0); p < 3; p++ {
						e, _ := snap.Rate("clickstream", p)
						c, _ := snap.ConsumeRate("app", "clickstream", p)
						sumEnd += e
						sumRead += c
					}
					for _, l := range live.Lags {
						if l.Group == "app" && l.Topic == "clickstream" {
							read = l.Rate
						}
					}
					since := r.clk.Now().Sub(hour)
					if math.Abs(sumEnd-live.Rates["clickstream"]) > 1e-6 {
						t.Errorf("%s after the hour: the partitions produce %.6f msg/s, the topic %.6f", since, sumEnd, live.Rates["clickstream"])
					}
					if math.Abs(sumRead-read) > 1e-6 {
						t.Errorf("%s after the hour: the partitions are read at %.6f msg/s, the group %.6f", since, sumRead, read)
					}
				}
				r.clk.Advance(15 * time.Second)
			}
			if !flushed {
				t.Fatal("the hour was never crossed")
			}
		})
	}
}
