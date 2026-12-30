package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"testing"
	"time"

	"koncierge/internal/series"
)

// The curves are the growth of the counters of the history, in msg/s, per half-hour: the internal topics are not in
// the produced, a hole in the history is null (not zero), and the answer is kept for five minutes.
func TestFleetRatesFromTheHistory(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	r.run(2)
	now := r.clk.Now()
	slot := now.Truncate(5 * time.Minute) // seedProduction writes on the slots
	from, to := slot.Add(-24*time.Hour), slot.Add(-20*time.Minute)
	holeFrom, holeTo := now.Add(-8*time.Hour), now.Add(-6*time.Hour)
	r.seedProduction("orders", from, to, func(time.Time) float64 { return 10 }, func(at time.Time) bool { return at.After(holeFrom) && at.Before(holeTo) })
	r.seedProduction("__consumer_offsets", from, to, func(time.Time) float64 { return 1000 }, func(time.Time) bool { return false })

	got := r.c.rates24h(r.ctx)
	if got == nil || len(got.Produced) != bandBuckets || len(got.Read) != bandBuckets {
		t.Fatalf("%+v", got)
	}
	for _, k := range []int{2, 10, 20, 40} {
		if p := got.Produced[k]; p == nil || math.Abs(*p-10) > 0.01 {
			t.Errorf("point %d: %v, want 10 (internal topics left out)", k, fmtRate(p))
		}
	}
	for _, k := range []int{34, 35} { // 8 h and 7 h ago: the hole
		if got.Produced[k] != nil {
			t.Errorf("point %d in the hole: %v, want null", k, *got.Produced[k])
		}
	}
	if got.Produced[bandBuckets-1] != nil && *got.Produced[bandBuckets-1] > 1000 {
		t.Errorf("last point: %v", *got.Produced[bandBuckets-1])
	}

	// kept five minutes, read again after
	r.clk.Advance(time.Minute)
	if again := r.c.rates24h(r.ctx); again != got {
		t.Error("read again inside the five minutes")
	}
	r.clk.Advance(5 * time.Minute)
	if again := r.c.rates24h(r.ctx); again == got {
		t.Error("not read again after the five minutes")
	}
}

// A counter that goes down (a reset) counts for nothing; no key gives null points, never zeros.
func TestFleetRatesWithoutDataAreNull(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	pts, err := r.c.counterRates(r.ctx, "topic_end", []string{"nothing"}, r.clk.Now().Unix(), ratesBucket, bandBuckets)
	if err != nil || len(pts) != bandBuckets {
		t.Fatalf("%v %d", err, len(pts))
	}
	for i, p := range pts {
		if p != nil {
			t.Errorf("point %d: %v", i, *p)
		}
	}
}

func fmtRate(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

// The block carries both fields as the page reads them. The request never computes the rates: the first one starts their
// refresh in the background, and the block has them once it is done.
func TestFleetBlockCarriesRatesAndTopology(t *testing.T) {
	rr := fleetRig(t)
	rr.must("root", localPassword).do("GET", "/api/v1/fleet/blocks?ids=prod-a,waiting", nil)
	ca, _ := rr.reg.Get("prod-a")
	ca.flowRates.wg.Wait()
	_, body := rr.must("root", localPassword).do("GET", "/api/v1/fleet/blocks?ids=prod-a,waiting", nil)
	var out struct {
		Blocks []struct {
			ID    string
			Rates *struct{ Produced, Read []*float64 }
			Topo  *struct {
				Racks []struct {
					Hosts []struct{ Brokers []struct{ ID int } }
				}
			} `json:"topology"`
		}
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil || len(out.Blocks) != 2 {
		t.Fatalf("%v: %s", err, body)
	}
	a := out.Blocks[0]
	if a.Rates == nil || len(a.Rates.Produced) != 48 || len(a.Rates.Read) != 48 || a.Topo == nil || len(a.Topo.Racks) == 0 || len(a.Topo.Racks[0].Hosts[0].Brokers) == 0 {
		t.Errorf("prod-a: %s", body)
	}
	if n := out.Blocks[1]; n.Rates != nil || n.Topo != nil {
		t.Errorf("a cluster being read has neither: %+v", n)
	}
}

// A point that is not after the last one of its key (a block waiting in memory, out of order) has no duration: it gives
// no rate and does not disturb the pairs that follow.
func TestFleetRatesIgnoreOutOfOrderPoints(t *testing.T) {
	to := int64(1_000_000)
	from := to - 24*3600
	acc := newRatesAcc(from, to, bandBuckets)
	step := int32(300)
	acc.add("a", series.Block{Start: to - 3000, Step: step, Vals: []int64{0, 3000}}) // 10 msg/s
	acc.add("a", series.Block{Start: to - 3000, Step: step, Vals: []int64{9000}})    // same date again: ignored
	acc.add("a", series.Block{Start: to - 3600, Step: step, Vals: []int64{100}})     // earlier: ignored
	got := acc.points()
	k := min(int((to-2700-from-1)/ratesBucket), bandBuckets-1)
	if got[k] == nil || math.Abs(*got[k]-10) > 0.001 {
		t.Fatalf("point %d: %v, want 10", k, fmtRate(got[k]))
	}
	for i, p := range got {
		if p != nil && (math.IsInf(*p, 0) || math.IsNaN(*p) || *p < 0) {
			t.Errorf("point %d: %v", i, *p)
		}
	}
}

// A request never computes: it gives what is in memory (nothing at first), and a memory missing or too old starts one
// refresh in the background, never two at once.
func TestFleetRatesRequestNeverComputes(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	r.run(2)
	now := r.clk.Now()
	slot := now.Truncate(5 * time.Minute)
	r.seedProduction("orders", slot.Add(-24*time.Hour), slot.Add(-20*time.Minute), func(time.Time) float64 { return 10 }, func(time.Time) bool { return false })

	m := &r.c.flowRates
	m.mu.Lock() // a refresh that read under the lock would block here
	var first *FleetRates
	done := make(chan struct{})
	go func() {
		defer close(done)
		first = r.c.ratesNow()
		for range 5 {
			r.c.ratesNow()
		}
	}()
	m.mu.Unlock()
	<-done
	if first != nil {
		t.Error("rates before any refresh ended")
	}
	m.wg.Wait()
	m.mu.Lock()
	runs := m.runs
	m.mu.Unlock()
	if runs != 1 {
		t.Errorf("%d refreshes for the first requests, want 1", runs)
	}
	got := r.c.ratesNow()
	if got == nil || len(got.Produced) != bandBuckets {
		t.Fatalf("after the refresh: %+v", got)
	}
	m.wg.Wait()
	if m.runs != 1 {
		t.Errorf("a fresh memory started a refresh: %d", m.runs)
	}

	// too old: the stale value is served now, one refresh replaces it
	r.clk.Advance(ratesKeep + time.Minute)
	if again := r.c.ratesNow(); again != got {
		t.Error("the old rates were not served while the refresh runs")
	}
	r.c.ratesNow()
	m.wg.Wait()
	if m.runs != 2 {
		t.Errorf("%d refreshes after the memory aged, want 2", m.runs)
	}
	if fresh := r.c.ratesNow(); fresh == got {
		t.Error("the refresh did not replace the rates")
	}
}

// The loop of the home screen keeps the curves ready: whoever opens it first, hours after the start, is given both at once.
func TestTheCurvesOfTheFleetWaitForTheFirstVisit(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	r.run(2)
	ctx, stop := context.WithCancel(r.ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.reg.follow(ctx, r.c)
	}()
	for passed := time.Duration(0); passed < 4*time.Hour; passed += 10 * time.Minute { // more than a slot of each span
		r.clk.BlockUntil(1) // the loop waits for its next pass
		r.clk.Advance(10 * time.Minute)
	}
	r.clk.BlockUntil(1)
	r.c.SettleRates()
	stop()
	<-done
	for _, span := range []string{"24h", "7d"} {
		if rates, state := r.c.ratesStated(span); rates == nil {
			t.Errorf("%s: the first visit is given no curve (%s)", span, state)
		}
	}
	r.c.SettleRates()
}

// The week of the fleet: 56 points of 3 hours, kept for an hour, served by the blocks with span=7d.
func TestFleetRatesOverAWeek(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	r.run(2)
	slot := r.clk.Now().Truncate(5 * time.Minute)
	r.seedProduction("orders", slot.Add(-6*24*time.Hour), slot.Add(-20*time.Minute), func(time.Time) float64 { return 10 }, func(time.Time) bool { return false })

	got := r.c.ratesOver(r.ctx, "7d")
	if got == nil || len(got.Produced) != 56 || len(got.Read) != 56 {
		t.Fatalf("%+v", got)
	}
	for _, k := range []int{10, 30, 54} {
		if p := got.Produced[k]; p == nil || math.Abs(*p-10) > 0.01 {
			t.Errorf("point %d: %v, want 10", k, fmtRate(p))
		}
	}
	if got.Produced[0] != nil {
		t.Errorf("before the history: %v, want null", *got.Produced[0])
	}
	r.clk.Advance(30 * time.Minute)
	if r.c.ratesOver(r.ctx, "7d") != got {
		t.Error("read again inside the hour")
	}
	if day := r.c.ratesOver(r.ctx, "24h"); day == nil || len(day.Produced) != 48 {
		t.Errorf("the 24 hours: %+v", day)
	}
	b := r.c.blockOver(r.ctx, true, "7d")
	if b.Rates != nil && len(b.Rates.Produced) != 56 {
		t.Errorf("block: %d points", len(b.Rates.Produced))
	}
}

// Each cluster asked once for its week is served, and no week is computed while another one holds the queue.
func TestTheWeeksOfTheFleetWaitTheirTurn(t *testing.T) {
	yaml := "clusters:\n"
	for i := range 12 {
		yaml += fmt.Sprintf("  - id: c%d\n    name: C%d\n    sim: small\n", i, i)
	}
	yaml += "  - id: demo\n    name: Demo\n    sim: small\n"
	r := rigWith(t, yaml)
	var all []*Cluster
	for i := range 12 {
		c, _ := r.reg.Get(fmt.Sprintf("c%d", i))
		c.coll.CollectTopology(r.ctx)
		all = append(all, c)
	}
	weekSlot <- struct{}{} // a computation under way
	for _, c := range all {
		if c.ratesFor("7d") != nil {
			t.Errorf("%s: rates before its turn", c.Cfg.ID)
		}
	}
	time.Sleep(50 * time.Millisecond)
	for _, c := range all {
		c.weekRates.mu.Lock()
		if c.weekRates.items != nil {
			t.Errorf("%s: computed beside another one", c.Cfg.ID)
		}
		c.weekRates.mu.Unlock()
	}
	<-weekSlot
	for _, c := range all {
		c.SettleRates()
		c.weekRates.mu.Lock()
		if c.weekRates.items == nil || c.weekRates.runs != 1 {
			t.Errorf("%s: not served (%d runs)", c.Cfg.ID, c.weekRates.runs)
		}
		c.weekRates.mu.Unlock()
	}
}
