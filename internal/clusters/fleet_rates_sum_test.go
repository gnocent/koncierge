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
