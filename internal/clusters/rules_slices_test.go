package clusters

import (
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/sim"
)

// seedSamples writes the total of a topic (topic_end) and the date of the last capture of each slice
// (capture_at) as a collection that does not read every slice to its end would have: lastAt gives the
// date of the last capture of the slice that starts at s (Unix seconds), false for a slice that has none;
// the topic is produced at rate(s) msg/s during the slice, collected or not.
func (r *rig) seedSamples(topic string, from, to time.Time, rate func(s int64) float64, lastAt func(s int64) (int64, bool)) {
	r.t.Helper()
	const step = int64(collector.StepAgg)
	totals, ats := map[int64]int64{}, map[int64]int64{}
	var total float64
	prev := from.Unix()
	for s := from.Unix(); s <= to.Unix(); s += step {
		at, ok := lastAt(s)
		if !ok {
			// The production goes on, unseen, up to the end of the slice.
			total += rate(s) * float64(s+step-prev)
			prev = s + step
			continue
		}
		total += rate(s) * float64(at-prev)
		prev = at
		totals[s], ats[s] = int64(total), at
	}
	r.seedRaw(collector.KindTopicEnd, topic, from, to, func(t time.Time) (int64, bool) {
		v, ok := totals[t.Unix()]
		return v, ok
	})
	r.seedRaw(collector.KindCaptureAt, collector.CaptureKey, from, to, func(t time.Time) (int64, bool) {
		v, ok := ats[t.Unix()]
		return v, ok
	})
}

// A slice of 5 minutes where the collection stopped at its second minute is not a measure: the
// total at its last sample is that of a part of the slice, and a speed divided by 300 s would be a
// fall of 60 % that is not one. Neither the value nor the reference of a rule is taken from it, and
// the slice that follows a stop does not make a peak from it either.
func TestAPartialSliceIsNotAMeasure(t *testing.T) {
	r := rigRules(t, relSmall+
		"    - {name: drop-1h, metric: topic.produced, vs: 1h, op: \"<\", value: -50}\n"+
		"    - {name: spike-1h, metric: topic.produced, vs: 1h, op: \">\", value: 50}\n"+
		"    - {name: seen, metric: topic.produced, vs: 1h, op: \">\", value: -100}\n")
	r.run(2)
	b := r.base()
	v := b.Add(-5 * time.Minute).Unix() // the last slice that is over at b+1m
	from, to := b.Add(-3*time.Hour), b.Add(40*time.Minute)
	steady := func(int64) float64 { return 100 }
	// The collection stops two minutes into the slice of the value, and comes back at b+3m.
	stopped := func(s int64) (int64, bool) {
		if s == v {
			return s + 120, true
		}
		return s + 299, true
	}
	r.seedSamples("clickstream", from, to, steady, stopped)
	// orders has really fallen from b, a collection that stopped for every topic at once.
	r.seedSamples("orders", from, to, func(s int64) float64 {
		if s >= b.Unix() {
			return 20
		}
		return 100
	}, stopped)

	r.goTo(b.Add(time.Minute))
	r.evaluate()
	if got := r.relItemsOf("seen"); len(got) != 0 {
		t.Fatalf("a slice cut at its second minute has no measure: %s", names(got))
	}
	if got := r.relItemsOf("drop-1h"); len(got) != 0 {
		t.Fatalf("a fall of 60 %% that is not one: %s", names(got))
	}

	// The collection is back: the slice b is whole, but it is the speed over a partial slice that it would read.
	r.goTo(b.Add(6 * time.Minute))
	r.evaluate()
	if got := r.relItemsOf("spike-1h"); len(got) != 0 {
		t.Fatalf("a peak made of the production of a stop: %s", names(got))
	}
	if got := r.relItemsOf("seen"); len(got) != 0 {
		t.Fatalf("the slice after a partial one has no speed: %s", names(got))
	}

	// One slice later both of its slices are whole: a measure again, and the right one; the fall of orders is found.
	r.goTo(b.Add(11 * time.Minute))
	r.evaluate()
	got := r.relItemsOf("seen")
	c, ok := got["clickstream"]
	if !ok || c.Reading == nil || math.Abs(*c.Reading-100) > 0.5 {
		t.Fatalf("after the return: %+v", got)
	}
	if got := r.relItemsOf("spike-1h"); len(got) != 0 {
		t.Fatalf("a peak after the return: %s", names(got))
	}
	if got := r.relItemsOf("drop-1h"); names(got) != "orders" {
		t.Fatalf("the fall of orders after the return: %s", names(got))
	}
}

// The reference is a measure as the value is: the slice of an hour earlier, cut by a stop, is not one,
// and the one that follows it (read against it) is not a speed. Without the rule, a reference made
// of the production of the stop is a fall of the value that is not one.
func TestAPartialSliceIsNoReference(t *testing.T) {
	r := rigRules(t, relSmall+
		"    - {name: drop-1h, metric: topic.produced, vs: 1h, op: \"<\", value: -50}\n"+
		"    - {name: seen, metric: topic.produced, vs: 1h, op: \">\", value: -100}\n"+
		"    - {name: seen-1d, metric: topic.produced, vs: 1d, op: \">\", value: -100}\n")
	r.run(2)
	b := r.base()
	v := b.Add(-5 * time.Minute).Unix()
	ref := v - 3600
	from, to := b.Add(-3*24*time.Hour), b.Add(time.Hour)
	// The collection stopped 30 s into the slice before the reference and came back in the reference.
	r.seedSamples("clickstream", from, to,
		func(s int64) float64 {
			if s >= v-300 { // the value: 90 msg/s against the 100 of the hour before: a fall of 10 %
				return 90
			}
			return 100
		},
		func(s int64) (int64, bool) {
			if s == ref-300 {
				return s + 30, true
			}
			return s + 299, true
		})
	r.goTo(b.Add(time.Minute))
	r.evaluate()
	if got := r.relItemsOf("drop-1h"); len(got) != 0 {
		t.Fatalf("a fall of 10 %% that crosses 50 %%: %s", names(got))
	}
	if got := r.relItemsOf("seen"); len(got) != 0 {
		t.Errorf("a reference taken from a partial slice: %s", names(got))
	}
	// The value is a measure: against the day before, whose slices are whole, it is read.
	c := r.relItemsOf("seen-1d")["clickstream"]
	if c.Reading == nil || math.Abs(*c.Reading-90) > 0.5 || c.Reference == nil || math.Abs(*c.Reference-100) > 0.5 {
		t.Fatalf("the value against the day: %+v", c)
	}
}

// The speed is the rise of the total over the time that really went between the two last samples of
// the slices, not over 300 s: a collection that is late in its slices gives the speed there was.
func TestTheSpeedIsDividedByTheRealTime(t *testing.T) {
	r := rigRules(t, relSmall+"    - {name: seen, metric: topic.produced, vs: 1h, op: \">\", value: -100}\n")
	r.run(2)
	b := r.base()
	from, to := b.Add(-3*time.Hour), b.Add(time.Hour)
	// The last capture of a slice comes from 45 s before its end to its end: whole slices, uneven times.
	r.seedSamples("clickstream", from, to, func(int64) float64 { return 100 }, func(s int64) (int64, bool) {
		if (s/300)%2 == 0 {
			return s + 255, true
		}
		return s + 299, true
	})
	r.goTo(b.Add(time.Minute))
	r.evaluate()
	c := r.relItemsOf("seen")["clickstream"]
	if c.Reading == nil || math.Abs(*c.Reading-100) > 0.5 || c.Reference == nil || math.Abs(*c.Reference-100) > 0.5 {
		t.Fatalf("%+v", c)
	}
}

// The replay reads the slices as the rule does: a slice cut by a stop of the collection is no
// measure, so that it makes neither a fall nor, for the slice after it, a peak that would have
// sounded the rule; a fall that was real still does.
func TestTheReplayDoesNotMakeAFallOfAPartialSlice(t *testing.T) {
	r := rigRules(t, relSmall+
		"    - {name: drop-1h, metric: topic.produced, vs: 1h, op: \"<\", value: -50}\n"+
		"    - {name: spike-1h, metric: topic.produced, vs: 1h, op: \">\", value: 50}\n")
	r.run(2)
	b := r.base()
	v := b.Add(-5 * time.Minute).Unix()
	from, to := b.Add(-3*24*time.Hour), b.Add(time.Hour)
	// Two stops, a day apart: the collection is cut two minutes into a slice and is back in the next.
	stopped := func(s int64) (int64, bool) {
		if s == v || s == v-12*3600 {
			return s + 120, true
		}
		return s + 299, true
	}
	r.seedSamples("clickstream", from, to, func(int64) float64 { return 100 }, stopped)
	// orders has really fallen, for two hours.
	r.seedSamples("orders", from, to, func(s int64) float64 {
		if s > b.Add(-4*time.Hour).Unix() && s <= b.Add(-2*time.Hour).Unix() {
			return 20
		}
		return 100
	}, stopped)
	r.goTo(b.Add(time.Minute))
	got := r.replayed()
	for _, name := range []string{"drop-1h", "spike-1h"} {
		rep := got[name].Replay
		if rep == nil || rep.State != replayOK {
			t.Fatalf("%s: %+v", name, rep)
		}
		for _, e := range rep.Episodes {
			if e.Top != "orders" || e.Objects != 1 {
				t.Errorf("%s: an episode that is not the fall of orders: %+v", name, e)
			}
		}
	}
	if rep := got["drop-1h"].Replay; rep.Count != 1 {
		t.Errorf("the fall of orders: %+v", rep)
	}
}

// liveRate is the speed of a topic over the slices of 5 minutes the collection of the rig has written
// (buffer and store), from the first slice to the last.
func (r *rig) liveRate(topic string, from, to time.Time) float64 {
	r.t.Helper()
	blk, err := r.c.coll.Series(r.ctx, collector.KindTopicEnd, topic, collector.StepAgg, from.Unix(), to.Unix())
	if err != nil {
		r.t.Fatal(err)
	}
	pts := blk.Points(from.Unix(), to.Unix()+1)
	if len(pts) < 2 {
		r.t.Fatalf("%d points of %s", len(pts), topic)
	}
	a, b := pts[0], pts[len(pts)-1]
	return float64(b.V-a.V) / float64(b.T-a.T)
}

// midnightRig plays the collection through midnight UTC with the clock of the rig and no flush of the
// series after it: clickstream has fallen to a fifth of what it made the day before, steady is steady.
// It stops a minute after midnight, when the last slice that is over is that of 23:55, whose block is
// the day before's and is not stored yet. flushAt, when not zero, is the time of a flush before it, as
// the periodic one of the collection would have made.
func midnightRig(t *testing.T, flushAt time.Duration) *rig {
	t.Helper()
	r := rigRules(t, relSmall+
		"    - {name: drop-1d, metric: topic.produced, vs: 1d, op: \"<\", value: -50}\n"+
		"    - {name: seen-1d, metric: topic.produced, vs: 1d, op: \">\", value: -100}\n")
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "steady", Partitions: 2, RF: 1, RateMsgsPerSec: 20}); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	midnight := time.Date(2026, 10, 29, 0, 0, 0, 0, time.UTC)
	r.goTo(midnight.Add(-30 * time.Minute))
	r.run(60) // 15 minutes
	rate := func(topic string) float64 {
		return r.liveRate(topic, midnight.Add(-30*time.Minute), midnight.Add(-15*time.Minute))
	}
	clickRate, steadyRate := rate("clickstream"), rate("steady")
	day := midnight.Add(-24 * time.Hour)
	from, to := day.Add(-2*time.Hour), day.Add(24*time.Hour-time.Second)
	// The day before: five times the speed for clickstream, the same for steady.
	r.seedProduction("clickstream", from, to, func(time.Time) float64 { return 5 * clickRate }, nil)
	r.seedProduction("steady", from, to, func(time.Time) float64 { return steadyRate }, nil)
	if flushAt != 0 {
		r.run(int((flushAt + 15*time.Minute) / (15 * time.Second)))
		r.c.coll.Flush(r.ctx)
	}
	r.run(int((midnight.Add(time.Minute).Sub(r.clk.Now())) / (15 * time.Second)))
	return r
}

// At midnight the block of the day that ends is closed and waits for its write, which may be five
// minutes away: the slice of 23:55 is read in it. The fall of clickstream is still a problem, with
// its reading, and steady, steady, is read and does not cross.
func TestARelativeRuleReadsTheSliceOfTheDayThatEnded(t *testing.T) {
	r := midnightRig(t, 0)
	r.evaluate()
	cross, seen := r.relItemsOf("drop-1d"), r.relItemsOf("seen-1d")
	if names(cross) != "clickstream" {
		t.Fatalf("the fall at 00:01: %s", names(cross))
	}
	for _, topic := range []string{"clickstream", "steady"} {
		if it := seen[topic]; it.Reading == nil || it.Reference == nil {
			t.Errorf("%s at 00:01: %+v", topic, it)
		}
	}
	if it := seen["steady"]; it.Change == nil || math.Abs(*it.Change) > 10 {
		t.Errorf("steady is steady: %+v", it)
	}
	// The slice is kept for the five minutes it is the last one over: the cycles that follow read the same.
	r.clk.Advance(2 * time.Minute)
	r.evaluate()
	if got := r.relItemsOf("drop-1d"); names(got) != "clickstream" {
		t.Fatalf("the fall at 00:03: %s", names(got))
	}
}

// The same with a flush before midnight, as the collection makes every five minutes: what it stored
// of the slice of 23:55 is the older version of it, which is not the slice (a sample of the middle of
// it), and the closed block that waits is the right one.
func TestAFlushBeforeMidnightDoesNotMakeAFallOfTheLastSlice(t *testing.T) {
	r := midnightRig(t, -4*time.Minute)
	r.evaluate()
	if got := r.relItemsOf("drop-1d"); names(got) != "clickstream" {
		t.Fatalf("a steady topic that falls with a stale slice, or the fall that is lost: %s", names(got))
	}
	for _, topic := range []string{"clickstream", "steady"} {
		if it := r.relItemsOf("seen-1d")[topic]; it.Reading == nil {
			t.Errorf("%s has no reading: %+v", topic, it)
		}
	}
}

// A value that is not there in the slice that has just ended may still come (a cycle that was slow
// writes its sample after the end of the slice): it is not kept for the whole slice as a slice with no
// measure, and the cycle that follows reads it.
func TestAnAbsentValueIsReadAgainWhileItMayCome(t *testing.T) {
	r := rigRules(t, relSmall+"    - {name: seen, metric: topic.produced, vs: 1h, op: \">\", value: -100}\n")
	r.run(2)
	b := r.base()
	from, to := b.Add(-3*time.Hour), b.Add(time.Hour)
	vslot := b.Add(-5 * time.Minute)
	// No sample of the slice of the value (nor the one before it) yet, 10 s after its end.
	r.seedProduction("clickstream", from, to, func(time.Time) float64 { return 100 }, func(t time.Time) bool {
		return t.Equal(vslot) || t.Equal(vslot.Add(-5*time.Minute))
	})
	r.goTo(b.Add(10 * time.Second))
	r.evaluate()
	if got := r.relItemsOf("seen"); len(got) != 0 {
		t.Fatalf("%s", names(got))
	}
	r.seedProduction("clickstream", from, to, func(time.Time) float64 { return 100 }, nil)
	r.clk.Advance(30 * time.Second)
	r.evaluate()
	if got := r.relItemsOf("seen"); names(got) != "clickstream" {
		t.Fatalf("the value that came after the end of its slice: %s", names(got))
	}
	// An hour later, a slice with no measure is kept as such: no reading of it again in the same slice.
	r.goTo(b.Add(2*time.Hour + 2*time.Minute))
	r.evaluate()
	reads := r.c.rules.Load().rel.reads.Load()
	for i := 0; i < 4; i++ {
		r.clk.Advance(30 * time.Second)
		r.evaluate()
	}
	if now := r.c.rules.Load().rel.reads.Load(); now != reads {
		t.Errorf("%d readings more in the same slice", now-reads)
	}
}

// A replay that fails (here, out of time) is a result like the others: it says so, with its cause, and
// is kept for as long, so that the screen that asks every few seconds does not start it again each time;
// after that it is made again.
func TestAReplayThatFailsIsKeptAndNotStartedAgain(t *testing.T) {
	r := rigRules(t, relSmall+"    - {name: busy, metric: topic.produced, op: \">\", value: 1}\n")
	r.run(2)
	defer replayTimeout.Store(0)
	replayTimeout.Store(int64(time.Nanosecond))
	var got replayItem
	deadline := time.Now().Add(20 * time.Second)
	for {
		got = r.rulesNow()["busy"]
		if got.Replay != nil && got.Replay.State != replayPending {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("still pending: %+v", got.Replay)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got.Replay.State != replayFailed || got.Replay.Reason != "timeout" {
		t.Fatalf("%+v", got.Replay)
	}
	runs := r.c.replay.runs.Load()
	for i := 0; i < 20; i++ { // the screens ask every 3 to 10 s
		r.clk.Advance(5 * time.Second)
		if st := r.rulesNow()["busy"].Replay; st == nil || st.State != replayFailed {
			t.Fatalf("%+v", st)
		}
	}
	time.Sleep(50 * time.Millisecond)
	if now := r.c.replay.runs.Load(); now != runs {
		t.Fatalf("a failed replay started again: %d computations more", now-runs)
	}
	// Past the time it is kept, a new computation is made, which here succeeds.
	replayTimeout.Store(0)
	r.clk.Advance(replayKeep)
	r.rulesNow()
	deadline = time.Now().Add(20 * time.Second)
	for r.rulesNow()["busy"].Replay.State != replayOK {
		if time.Now().After(deadline) {
			t.Fatalf("not made again: %+v", r.rulesNow()["busy"].Replay)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// The replay of a rule on events reads the window the screens show (the retention of the aggregates), not
// the whole journal: an event older than that is not counted, and the window says where it starts.
func TestTheReplayOfARuleOnEventsIsBoundedToTheWindow(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	r.run(2)
	r.reg.SetEventRules(r.server.Store(), []config.EventRule{{Name: "any", Types: []string{"topic_created"}}})
	record := func() {
		if _, err := r.c.hist.RecordEvent(r.ctx, "topic_created", "info", "x", 0, nil); err != nil {
			t.Fatal(err)
		}
	}
	record()
	r.clk.Advance(20 * 24 * time.Hour)
	r.run(2)
	record()
	rep := r.replayed()["any"].Replay
	want := r.clk.Now().Add(-15 * 24 * time.Hour).UnixMilli()
	if rep.State != replayOK || rep.Count != 1 || rep.From < want-60_000 || rep.From > want+60_000 {
		t.Errorf("%+v (window from %d)", rep, want)
	}
}

// A task of the background is not started once the cluster stops, whichever goroutine asks, and the stop
// waits for the ones that started.
func TestNoTaskStartsWhileTheClusterStops(t *testing.T) {
	r := newRig(t)
	var started, over atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Go(func() {
			for j := 0; j < 200; j++ {
				if r.c.background(func() { started.Add(1); time.Sleep(time.Microsecond); over.Add(1) }) {
					continue
				}
				return
			}
		})
	}
	time.Sleep(time.Millisecond)
	r.c.stopBackground()
	if started.Load() != over.Load() {
		t.Errorf("%d tasks started, %d over after the stop", started.Load(), over.Load())
	}
	n := started.Load()
	wg.Wait()
	if r.c.background(func() { started.Add(1) }) || started.Load() != n {
		t.Errorf("a task started after the stop")
	}
}

// An object that a restart put back in the problem of a relative rule, and that no reading has confirmed, is
// listed with no reading: the threshold it was seeded with is a percentage, not a measure.
func TestASeededObjectOfARelativeRuleHasNoReadingYet(t *testing.T) {
	r := rigRules(t, relSmall+"    - {name: drop-1h, metric: topic.produced, vs: 1h, op: \"<\", value: -50, for: 10m}\n")
	r.run(2)
	set := r.c.rules.Load()
	set.track.Seed(set.rules[0], []string{"ghost"})
	r.goTo(r.base().Add(time.Minute))
	r.evaluate()
	got := r.relItemsOf("drop-1h")
	g, ok := got["ghost"]
	if !ok {
		t.Fatalf("the seeded object is not listed: %s", names(got))
	}
	if g.Reading != nil || g.Reference != nil || g.Change != nil {
		t.Errorf("a value for an object no reading has confirmed: %+v", g)
	}
	if body := r.rawGetOK("/api/v1/clusters/demo/issues"); strings.Contains(body, `"reading":-50`) {
		t.Errorf("the threshold is given as a reading: %s", body)
	}
}
