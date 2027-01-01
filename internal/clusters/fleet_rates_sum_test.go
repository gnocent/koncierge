package clusters

import (
	"math"
	"testing"
	"time"
)

// The curve is the flow of the cluster: the rates of the topics add up, they are not averaged.
func TestFleetRatesAddTheTopics(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	r.run(2)
	slot := r.clk.Now().Truncate(5 * time.Minute)
	from, to := slot.Add(-24*time.Hour), slot.Add(-20*time.Minute)
	r.seedProduction("orders", from, to, func(time.Time) float64 { return 10 }, nil)
	r.seedProduction("payments", from, to, func(time.Time) float64 { return 90 }, nil)

	got := r.c.rates24h(r.ctx)
	if got == nil {
		t.Fatal("no rates")
	}
	if p := got.Produced[10]; p == nil || math.Abs(*p-100) > 0.01 {
		t.Errorf("two topics at 10 and 90 msg/s: %v, want 100", fmtRate(p))
	}
}

// A topic deleted during the period still counts in it.
func TestFleetRatesCountTheTopicsOfThePeriod(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	r.run(2)
	slot := r.clk.Now().Truncate(5 * time.Minute)
	from, to := slot.Add(-24*time.Hour), slot.Add(-20*time.Minute)
	r.seedProduction("orders", from, to, func(time.Time) float64 { return 10 }, nil)
	r.seedProduction("deleted-since", from, to, func(time.Time) float64 { return 90 }, nil)
	r.seedProduction("__consumer_offsets", from, to, func(time.Time) float64 { return 1000 }, nil)

	got := r.c.rates24h(r.ctx)
	if got == nil {
		t.Fatal("no rates")
	}
	if p := got.Produced[10]; p == nil || math.Abs(*p-100) > 0.01 {
		t.Errorf("a topic of today at 10 msg/s and a deleted one at 90: %v, want 100", fmtRate(p))
	}
}

// The curve says when it ends, and one that is older than a slot is not given: it would be read as ending now.
func TestFleetRatesOlderThanASlotAreNotServed(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	r.run(2)
	for _, span := range []string{"24h", "7d"} {
		end := r.clk.Now().UnixMilli()
		got := r.c.ratesOver(r.ctx, span)
		if got == nil || got.To != end {
			t.Fatalf("%s: %+v, want it to end at %d", span, got, end)
		}
		m, _ := r.c.ratesMemoOf(span)
		slot := levelSpans[span].window / time.Duration(levelSpans[span].slots)
		r.clk.Advance(slot - time.Second)
		if r.c.ratesFor(span) == nil {
			t.Errorf("%s: not given within a slot", span)
		}
		m.wg.Wait()
		r.clk.Advance(slot + time.Second)
		if old := r.c.ratesFor(span); old != nil {
			t.Errorf("%s: a curve more than a slot old is given: ends at %d", span, old.To)
		}
		m.wg.Wait()
		if now := r.c.ratesFor(span); now == nil || now.To <= end {
			t.Errorf("%s: not refreshed: %+v", span, now)
		}
	}
}

// A curve that cannot be computed is told apart from one that is being computed; a cluster with no topology in memory
// (unreachable since the start) has its curve from the topics of the history.
func TestFleetRatesThatCannotBeComputedAreSaid(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	slot := r.clk.Now().Truncate(5 * time.Minute)
	r.seedProduction("orders", slot.Add(-24*time.Hour), slot.Add(-20*time.Minute), func(time.Time) float64 { return 10 }, nil)
	if r.c.coll.Latest().Topology != nil {
		t.Fatal("the rig has read the cluster")
	}
	if rates, state := r.c.ratesStated("24h"); rates != nil || state != ratesComputing {
		t.Errorf("at first: %+v %q", rates, state)
	}
	r.c.SettleRates()
	rates, state := r.c.ratesStated("24h")
	if rates == nil || state != "" || rates.Produced[10] == nil || math.Abs(*rates.Produced[10]-10) > 0.01 {
		t.Errorf("without a topology: %+v %q", rates, state)
	}
	r.c.hist = nil
	if rates, state := r.c.ratesStated("24h"); rates != nil || state != ratesUnavailable {
		t.Errorf("without a history: %+v %q", rates, state)
	}
}

// holdMeans sets the mean sizes that the rates of the rig will use, in place of those of the simulated topology.
func holdMeans(t *testing.T, r *rig, means map[string]int64) {
	t.Helper()
	snap := r.c.coll.Latest()
	if snap.Topology == nil || snap.Offsets == nil {
		t.Fatal("no reading")
	}
	m := &r.c.cols
	m.mu.Lock()
	m.means, m.meansTopo, m.meansOff = means, snap.Topology, snap.Offsets
	m.mu.Unlock()
}

// The flow in bytes is the sum of the topics at their own mean size, a floor where a topic of unknown size moves too,
// nothing where only such a topic moves, and absent when no size is known.
func TestFleetRatesSayTheirBytes(t *testing.T) {
	const cfg = "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n"
	r := rigWith(t, cfg)
	r.run(2)
	slot := r.clk.Now().Truncate(5 * time.Minute)
	from, to := slot.Add(-24*time.Hour), slot.Add(-20*time.Minute)
	steady := func(v float64) func(time.Time) float64 { return func(time.Time) float64 { return v } }
	r.seedProduction("orders", from, from.Add(14*time.Hour), steady(10), nil)
	r.seedProduction("payments", from, from.Add(14*time.Hour), steady(90), nil)
	r.seedProduction("compacted", from.Add(10*time.Hour), to, steady(5), nil)
	holdMeans(t, r, map[string]int64{"orders": 100, "payments": 1000})

	// A group whose name holds a bar: the topic of the position is what follows the last bar, so its bytes are the topic's.
	r.seedCommits("team|billing|orders", from, to, 4)

	got := r.c.rates24h(r.ctx)
	if got == nil || len(got.ProducedBytes) != len(got.Produced) {
		t.Fatalf("no bytes: %+v", got)
	}
	if b := got.ProducedBytes[10]; b == nil || *b != 10*100+90*1000 {
		t.Errorf("orders at 10 msg/s of 100 B and payments at 90 of 1000 B: %v, want 91000", b)
	}
	if b := got.ProducedBytes[24]; b == nil || *b < 91000 || got.Produced[24] == nil || *got.Produced[24] < 100 {
		t.Errorf("with a topic of unknown size moving too: %v, a floor of 91000 or more", b)
	}
	if b := got.ReadBytes[10]; len(got.ReadBytes) != len(got.Read) || b == nil || *b != 4*100 {
		t.Errorf("a group « team|billing » reading orders at 4 msg/s of 100 B: %v, want 400", b)
	}
	if got.ProducedBytes[40] != nil {
		t.Errorf("only the topic of unknown size moves: %d, want none", *got.ProducedBytes[40])
	}
	if got.Produced[40] == nil {
		t.Error("the messages of that slot are still said")
	}
	if !got.ProducedBytesPartial {
		t.Error("a topic of unknown size moved: the figures are floors")
	}

	// No size known at all: the fields are absent, the messages stay.
	r = rigWith(t, cfg)
	r.run(2)
	r.seedProduction("orders", from, to, steady(10), nil)
	holdMeans(t, r, map[string]int64{})
	got = r.c.rates24h(r.ctx)
	if got == nil || got.Produced[10] == nil {
		t.Fatalf("no rates: %+v", got)
	}
	if got.ProducedBytes != nil || got.ReadBytes != nil || got.ProducedBytesPartial || got.ReadBytesPartial {
		t.Errorf("no size is known: %+v", got)
	}
}

// A slot where messages moved and whose bytes round to nothing says nothing: zero is said of a slot without a message.
func TestFleetRatesBytesThatRoundToNothingAreNull(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	r.run(2)
	slot := r.clk.Now().Truncate(5 * time.Minute)
	from, to := slot.Add(-24*time.Hour), slot.Add(-20*time.Minute)
	fast := from.Add(16 * time.Hour)
	r.seedProduction("orders", from, to, func(at time.Time) float64 {
		if at.Before(fast) {
			return 0.004
		}
		return 10
	}, nil)
	r.seedProduction("compacted", from, from.Add(8*time.Hour), func(time.Time) float64 { return 5 }, nil)
	holdMeans(t, r, map[string]int64{"orders": 100})
	got := r.c.rates24h(r.ctx)
	if got == nil || got.Produced[10] == nil || got.Produced[24] == nil || got.ProducedBytes == nil {
		t.Fatalf("no rates: %+v", got)
	}
	if b := got.ProducedBytes[10]; b != nil {
		t.Errorf("0.4 B/s known, a topic of unknown size moving: %d, want none", *b)
	}
	if b := got.ProducedBytes[24]; b != nil {
		t.Errorf("0.4 B/s, nothing else moving: %d, want none", *b)
	}
	if b := got.ProducedBytes[40]; b == nil || *b != 1000 {
		t.Errorf("10 msg/s of 100 B: %v, want 1000", b)
	}
}

// The rates of a cluster read in full before any size is known are kept for the short duration, even over the week: the second
// reading, after five minutes, has its bytes.
func TestFleetRatesWithoutSizesAreReadAgainAfterTheShortDuration(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	slot := r.clk.Now().Truncate(5 * time.Minute)
	from, to := slot.Add(-24*time.Hour), slot.Add(-20*time.Minute)
	r.run(2)
	r.seedProduction("orders", from, to, func(time.Time) float64 { return 10 }, nil)
	holdMeans(t, r, map[string]int64{})
	first := r.c.ratesOver(r.ctx, "7d")
	if first == nil || first.ProducedBytes != nil {
		t.Fatalf("no size is known yet: %+v", first)
	}
	holdMeans(t, r, map[string]int64{"orders": 100})
	if again := r.c.ratesOver(r.ctx, "7d"); again != first {
		t.Error("the week is computed again before the short duration")
	}
	r.clk.Advance(ratesKeep + time.Minute)
	second := r.c.ratesOver(r.ctx, "7d")
	if second == nil || second.ProducedBytes == nil {
		t.Fatalf("the week is still without its bytes five minutes after the first reading: %+v", second)
	}
}

// Rates computed before the first full reading of the cluster stand their whole duration, however long it stays out of reach, and are
// computed again as soon as it has been read: the week does not wait its hour to have its bytes.
func TestFleetRatesMadeBeforeTheFirstReadingWaitForItAlone(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	slot := r.clk.Now().Truncate(5 * time.Minute)
	r.seedProduction("orders", slot.Add(-24*time.Hour), slot.Add(-20*time.Minute), func(time.Time) float64 { return 10 }, nil)
	first := r.c.ratesOver(r.ctx, "7d")
	if first == nil || first.ProducedBytes != nil {
		t.Fatalf("no size is known yet: %+v", first)
	}
	r.clk.Advance(ratesKeep + time.Minute)
	if again := r.c.ratesOver(r.ctx, "7d"); again != first {
		t.Error("the cluster is still not read: the week was computed again")
	}
	r.run(2)
	holdMeans(t, r, map[string]int64{"orders": 100})
	if got := r.c.ratesOver(r.ctx, "7d"); got == nil || got.ProducedBytes == nil {
		t.Errorf("the cluster has been read, the week has no bytes: %+v", got)
	}
}

// A cluster read in full that never gives a size does not have its week read every five minutes for ever: after a few tries it waits
// the hour.
func TestFleetRatesThatNeverHaveSizesWaitTheLongDuration(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	r.run(2)
	holdMeans(t, r, map[string]int64{})
	var last *FleetRates
	for try := 1; try <= unsizedTries+1; try++ {
		got := r.c.ratesOver(r.ctx, "7d")
		if got == nil || got.ProducedBytes != nil {
			t.Fatalf("try %d: a size is known: %+v", try, got)
		}
		if got == last {
			t.Errorf("try %d: the rates without a size were not computed again after the short duration", try)
		}
		last = got
		r.clk.Advance(ratesKeep + time.Minute)
	}
	if got := r.c.ratesOver(r.ctx, "7d"); got != last {
		t.Error("after its tries, the week is still computed every five minutes")
	}
	r.clk.Advance(ratesKeepWeek)
	if got := r.c.ratesOver(r.ctx, "7d"); got == last {
		t.Error("the hour is past: the week is not computed again")
	}
}
