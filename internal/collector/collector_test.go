package collector

import (
	"context"
	"maps"
	"math"
	"math/rand/v2"
	"reflect"
	"sync"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/series"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// start is a Monday at noon: a run does not cross a week nor an hour too early.
var start = time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)

func testConfig() config.Cluster {
	return config.Cluster{
		ID: "demo", Name: "Demo", Sim: "small",
		Collect:   config.Collect{TopologyInterval: 30 * time.Second, OffsetsInterval: 15 * time.Second},
		Retention: config.Retention{Fine: 3 * time.Hour, Coarse: 72 * time.Hour, Aggregates: 360 * time.Hour, Topology: 360 * time.Hour},
	}
}

type rig struct {
	t    *testing.T
	ctx  context.Context
	clk  *clock.Manual
	cfg  config.Cluster
	dir  string
	sim  *sim.Cluster
	hist *store.History
	coll *Cluster
}

func newRig(t *testing.T) *rig {
	t.Helper()
	clk := clock.NewManual(start)
	src, err := sim.New("small", clk)
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, ctx: context.Background(), clk: clk, cfg: testConfig(), dir: t.TempDir(), sim: src}
	r.open()
	t.Cleanup(func() { r.hist.Close() })
	return r
}

// open opens the history and a new collector on the same simulator: a
// restart when called twice.
func (r *rig) open() {
	r.t.Helper()
	hist, err := store.OpenHistory(r.ctx, r.dir, r.cfg.ID, r.clk, r.cfg.Retention)
	if err != nil {
		r.t.Fatal(err)
	}
	r.hist = hist
	r.coll = New(r.cfg, r.sim, hist, Options{Clock: r.clk})
}

// run advances n offsets cycles of 15 s, with a topology every other cycle.
func (r *rig) run(n int) {
	r.t.Helper()
	for i := 0; i < n; i++ {
		if i%2 == 0 {
			r.coll.CollectTopology(r.ctx)
		}
		r.coll.CollectOffsets(r.ctx)
		r.clk.Advance(15 * time.Second)
	}
}

func TestLiveRatesAndLag(t *testing.T) {
	r := newRig(t)
	r.run(21)
	snap := r.coll.Latest()
	if snap.Topology == nil || snap.Offsets == nil || snap.Previous == nil {
		t.Fatalf("no reading: %+v", snap)
	}
	if h := r.coll.Health(); !h.LastTopologyOK || !h.LastOffsetsOK || h.TopologyError != "" {
		t.Errorf("health: %+v", h)
	}
	var rate float64
	tp := snap.Topology.Topic("clickstream")
	for _, p := range tp.Partitions {
		v, ok := snap.Rate("clickstream", p.ID)
		if !ok {
			t.Fatalf("no rate for partition %d", p.ID)
		}
		rate += v
	}
	if math.Abs(rate-60) > 6 {
		t.Errorf("clickstream rate = %.1f msg/s", rate)
	}
	sum := func(s *collectorLag) int64 {
		var total int64
		for _, p := range tp.Partitions {
			if l, ok := s.snap.Lag(s.group, "clickstream", p.ID); ok {
				total += l
			}
		}
		return total
	}
	before := sum(&collectorLag{snap, "clickstream-agg"})
	r.run(20)
	after := sum(&collectorLag{r.coll.Latest(), "clickstream-agg"})
	if after <= before {
		t.Errorf("clickstream-agg lag does not grow: %d then %d", before, after)
	}
}

type collectorLag struct {
	snap  Snapshot
	group string
}

func TestMachineLossIsReplayed(t *testing.T) {
	r := newRig(t)
	r.run(8)
	lost := r.clk.Now()
	r.sim.MachineDown("kafka-b")
	r.run(8)
	during := r.clk.Now().Add(-15 * time.Second)
	r.sim.MachineUp("kafka-b")
	r.run(40)

	before, _, err := r.hist.StateAt(r.ctx, lost.Add(-time.Second).UnixMilli())
	if err != nil || before == nil {
		t.Fatalf("state before: %v %v", before, err)
	}
	if len(before.Brokers) != 12 {
		t.Errorf("before: %d brokers", len(before.Brokers))
	}
	down, _, err := r.hist.StateAt(r.ctx, during.UnixMilli())
	if err != nil || down == nil {
		t.Fatalf("state during: %v %v", down, err)
	}
	if len(down.Brokers) != 8 || down.Broker(5) != nil {
		t.Errorf("during: %d brokers", len(down.Brokers))
	}
	if c := down.Counts(); c.UnderReplicated == 0 {
		t.Errorf("during: counts %+v", c)
	}
	for _, tp := range down.Topics {
		for _, p := range tp.Partitions {
			if p.Leader >= 5 && p.Leader <= 8 {
				t.Errorf("during: %s/%d still led by the lost broker %d", tp.Name, p.ID, p.Leader)
			}
		}
	}
	now, _, err := r.hist.StateAt(r.ctx, r.clk.Now().UnixMilli())
	if err != nil || now == nil || len(now.Brokers) != 12 {
		t.Fatalf("state after: %v %v", now, err)
	}

	items, err := r.hist.Timeline(r.ctx, start.UnixMilli(), r.clk.Now().UnixMilli(), 14)
	if err != nil {
		t.Fatal(err)
	}
	degraded, severe := false, false
	for _, b := range items {
		if b.Status == "yellow" || b.Status == "red" {
			degraded = true
		}
		if b.Events > 0 {
			severe = true
		}
	}
	if !degraded || !severe {
		t.Errorf("timeline shows no incident: %+v", items)
	}
	events, _, err := r.hist.Events(r.ctx, start.UnixMilli(), r.clk.Now().UnixMilli(), []string{"broker_left", "broker_joined"}, 100, nil)
	if err != nil {
		t.Fatal(err)
	}
	left, joined := 0, 0
	for _, e := range events {
		switch e.Type {
		case "broker_left":
			left++
		case "broker_joined":
			joined++
		}
	}
	if left != 4 || joined < 4 {
		t.Errorf("events: %d left, %d joined", left, joined)
	}
}

func TestSeriesFineCoarseAndAggregates(t *testing.T) {
	r := newRig(t)
	r.run(12)
	r.coll.maintain(r.ctx) // part of the points stored, part in the buffers
	r.run(12)
	from := start.Unix()
	to := r.clk.Now().Unix()
	key := source.PartitionKey("clickstream", 0)

	fine, err := r.coll.Series(r.ctx, KindEnd, key, StepFine, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if n := fine.Present(); n != 24 {
		t.Errorf("fine points: %d", n)
	}
	coarse, err := r.coll.Series(r.ctx, KindEnd, key, StepCoarse, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if n := coarse.Present(); n < 6 || n > 7 {
		t.Errorf("coarse points: %d", n)
	}
	points := fine.Points(from, to)
	for i := 1; i < len(points); i++ {
		if points[i].V < points[i-1].V {
			t.Fatalf("end offset went back: %+v", points[i-1:i+1])
		}
	}
	group, err := r.coll.Series(r.ctx, KindCommit, source.CommitKey("analytics", "orders", 0), StepFine, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if group.Present() != 24 {
		t.Errorf("commit points: %d", group.Present())
	}
	agg, err := r.coll.Series(r.ctx, KindGroupLag, "clickstream-agg|clickstream", StepAgg, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if agg.Present() == 0 {
		t.Error("no aggregate")
	}
}

// The rate at a date holds when the collection began inside a slice: two
// slices must span 5 minutes of traffic, not what is left of the first one.
func TestRateAtADateAfterAStartInsideASlice(t *testing.T) {
	r := newRig(t)
	r.clk.Advance(2 * time.Minute)
	r.run(40) // up to 12:12
	a, err := r.coll.AggregatesAt(r.ctx, start.Add(11*time.Minute).UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	if rate := a.Rates["clickstream"]; math.Abs(rate-60) > 6 {
		t.Errorf("clickstream at that date: %.1f msg/s", rate)
	}
}

// A topic with one reading at a date, or whose end went back, has no rate there: it is named, not told as 0.
func TestAggregatesAtSayTheRatesNotMeasured(t *testing.T) {
	r := newRig(t)
	t0 := start.Unix() / 300 * 300
	step := int64(StepAgg)
	r.coll.aggTopicEnd.Add("once", t0+step, 100)
	r.coll.aggTopicEnd.Add("back", t0, 100)
	r.coll.aggTopicEnd.Add("back", t0+step, 50)
	r.coll.aggTopicEnd.Add("quiet", t0, 100)
	r.coll.aggTopicEnd.Add("quiet", t0+step, 100)
	a, err := r.coll.AggregatesAt(context.Background(), (t0+2*step)*1000)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]bool{"once": true, "back": true}; !maps.Equal(a.RateUnknown, want) {
		t.Errorf("rates not measured: %v, want %v", a.RateUnknown, want)
	}
}

// A screen asks a new date several times at once: it is read once.
func TestAggregatesAskedSeveralTimesAtOnce(t *testing.T) {
	r := newRig(t)
	r.run(40)
	got := make([]*Aggregates, 4)
	var wg sync.WaitGroup
	for i := range got {
		wg.Go(func() {
			a, err := r.coll.AggregatesAt(r.ctx, start.Add(8*time.Minute).UnixMilli())
			if err != nil {
				t.Error(err)
			}
			got[i] = a
		})
	}
	wg.Wait()
	for _, a := range got {
		if a == nil || a != got[0] {
			t.Fatalf("the date was read more than once: %p", got)
		}
	}
}

// The past does not know its future: a group still stopped at a date reads
// as stopped, even when it caught up later in the same slice.
func TestADateDoesNotReadItsFuture(t *testing.T) {
	r := newRig(t)
	r.run(28) // up to 12:07
	at := r.clk.Now()
	if err := r.sim.SetGroupBehaviour("analytics", sim.CaughtUp); err != nil {
		t.Fatal(err)
	}
	r.run(24) // up to 12:13, the catching up inside the slice of 12:05
	a, err := r.coll.AggregatesAt(r.ctx, at.UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, g := range a.Lags {
		if g.Group == "analytics" {
			found = true
			if g.Lag == 0 {
				t.Errorf("analytics at that date: %+v", g)
			}
		}
	}
	if !found {
		t.Fatalf("no analytics at that date: %+v", a.Lags)
	}
}

// A restart in the middle of an hour keeps what was persisted before it.
func TestRestartKeepsTheSliceInProgress(t *testing.T) {
	r := newRig(t)
	r.run(12)
	r.coll.flush(r.ctx)
	r.hist.Close()
	r.open()
	r.run(12)
	r.coll.flush(r.ctx)
	key := source.PartitionKey("orders", 1)
	b, err := r.coll.Series(r.ctx, KindEnd, key, StepFine, start.Unix(), r.clk.Now().Unix())
	if err != nil {
		t.Fatal(err)
	}
	if n := b.Present(); n != 24 {
		t.Errorf("points after the restart: %d, want 24", n)
	}
}

func TestPrune(t *testing.T) {
	r := newRig(t)
	r.run(8)
	r.coll.flush(r.ctx)
	key := source.PartitionKey("orders", 1)
	now := r.clk.Now()
	r.coll.prune(r.ctx, now.Add(5*time.Hour))
	blocks, err := r.hist.GetSeries(r.ctx, KindEnd, key, start.Unix(), now.Unix())
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range blocks {
		if b.Step == StepFine {
			t.Errorf("fine block kept after 5 h: %+v", b.Start)
		}
	}
	if len(blocks) == 0 {
		t.Error("coarse blocks went with the fine ones")
	}
}

// A cluster that does not answer leaves the last reading in place and marks
// the timeline.
func TestRefreshStartsOverUntilShown(t *testing.T) {
	r := newRig(t)
	reads := 0
	r.coll.Refresh(time.Minute, func(*source.Topology) bool {
		reads++
		return reads == 3
	})
	if reads != 3 {
		t.Errorf("%d readings", reads)
	}
}

func TestFailure(t *testing.T) {
	r := newRig(t)
	r.run(4)
	r.coll.src = failing{r.sim}
	r.run(4)
	if h := r.coll.Health(); h.LastTopologyOK || h.TopologyError == "" {
		t.Errorf("health: %+v", h)
	}
	if r.coll.Latest().Topology == nil {
		t.Error("the last reading was dropped")
	}
	caps, err := r.hist.Captures(r.ctx, start.UnixMilli(), r.clk.Now().UnixMilli(), 1000)
	if err != nil {
		t.Fatal(err)
	}
	failed := 0
	for _, c := range caps {
		if c.Status == "failed" {
			failed++
		}
	}
	if failed == 0 {
		t.Errorf("no failed capture in %d", len(caps))
	}
}

type failing struct{ source.Source }

func (failing) Topology(context.Context) (*source.Topology, error) {
	return nil, context.DeadlineExceeded
}

func (failing) Offsets(context.Context, []string, []string) (*source.OffsetsSample, error) {
	return nil, context.DeadlineExceeded
}

// The points of a window are those of the merge of its blocks, without the
// merge: a later block wins a slot, as in series.Merge.
func TestWindowPointsIsTheMerge(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	day := series.DayStart(start.Unix())
	for range 500 {
		var blocks []series.Block
		for range 1 + rnd.IntN(4) {
			b := series.Block{Start: day - int64(rnd.IntN(2))*spanDay, Step: StepAgg, Vals: make([]int64, 1+rnd.IntN(288))}
			for i := range b.Vals {
				b.Vals[i] = series.Missing
				if rnd.IntN(3) > 0 {
					b.Vals[i] = rnd.Int64N(1000)
				}
			}
			blocks = append(blocks, b)
		}
		t0 := day - spanDay + rnd.Int64N(2*spanDay)
		from, to := t0-lagPastWindow, series.SpanStart(t0, int64(StepAgg))-1
		want := series.Merge(blocks...).Points(from, to)
		if got := windowPoints(blocks, from, to); !reflect.DeepEqual(got, want) {
			t.Fatalf("at %d: %v, merged %v", t0, got, want)
		}
	}
}
