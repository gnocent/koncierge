package clusters

import (
	"context"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/series"
)

// curvesFlow is what a flow asked for its curves (series=1) says of them.
type curvesFlow struct {
	Live        bool                 `json:"live"`
	Topics      []diag.FlowNode      `json:"topics"`
	Brokers     []diag.FlowNode      `json:"brokers"`
	Members     []diag.FlowNode      `json:"members"`
	Groups      []diag.FlowNode      `json:"groups"`
	From        int64                `json:"series_from"`
	Step        float64              `json:"series_step"`
	Produced    map[string]FlowCurve `json:"produced_series"`
	Read        map[string]FlowCurve `json:"read_series"`
	Lag         map[string]FlowCurve `json:"lag_series"`
	Unavailable bool                 `json:"series_unavailable"`
}

// seedCommits writes the commits of a group on a topic (group_commit) as a group reading `rate` messages per second would have made them.
func (r *rig) seedCommits(key string, from, to time.Time, rate float64) {
	r.t.Helper()
	r.seedRaw(collector.KindGroupCommit, key, from, to, func(t time.Time) (int64, bool) {
		return 1_000_000 + int64(rate*t.Sub(from).Seconds()), true
	})
}

// window is the query of a period ending at the last finished slot before now, cut into cols columns.
func (r *rig) window(span time.Duration, cols int) (q string, from, to time.Time) {
	to = time.Unix(r.clk.Now().Unix()/300*300, 0).UTC()
	from = to.Add(-span)
	now := r.clk.Now()
	return "&series=1&cols=" + strconv.Itoa(cols) + "&from=" + strconv.Itoa(int(now.Add(-span).UnixMilli())) + "&to=" + strconv.Itoa(int(now.UnixMilli())), from, to
}

// closeTo says that two figures are the same to a millionth.
func closeTo(a, b float64) bool { return math.Abs(a-b) <= 1e-6*math.Max(1, math.Abs(b)) }

// cellAt is the value of a column of a curve, false when it has none.
func cellAt(c FlowCurve, i int) (float64, bool) {
	if i >= len(c.Cells) || c.Cells[i] == nil {
		return 0, false
	}
	return *c.Cells[i], true
}

// The nodes of a flow asked for its curves have them over the period asked, in columns: a topic what it produces (a rate, the mean of
// its slots), a group what it reads, and its lag (the highest of its slots); a slot has a value only when every series that existed
// has a measure in it, and the curve of a group that began later begins later.
func TestTheFlowServesTheCurvesOfItsNodes(t *testing.T) {
	r := newRig(t)
	r.run(13)
	q, from, to := r.window(4*time.Hour, 48)
	r.seedProduction("orders", from.Add(-5*time.Minute), to, func(time.Time) float64 { return 10 }, func(time.Time) bool { return false })
	r.seedCommits("billing|orders", from.Add(-5*time.Minute), to, 5)
	hole := func(t time.Time) bool { return t.Sub(from) == 50*time.Minute || t.Sub(from) == 55*time.Minute }
	r.seedRaw(collector.KindGroupLag, "billing|orders", from, to, func(t time.Time) (int64, bool) {
		return 1000 + int64(t.Sub(from)/(5*time.Minute))*100, !hole(t)
	})
	r.seedRaw(collector.KindGroupLag, "analytics|orders", to.Add(-time.Hour), to, func(time.Time) (int64, bool) { return 7, true })

	var f curvesFlow
	if status := r.get("/api/v1/clusters/demo/flow?topic=orders"+q, &f); status != 200 || !f.Live {
		t.Fatalf("flow: %d", status)
	}
	if f.From != from.Unix() || f.Step != 300 || f.Unavailable {
		t.Fatalf("from %d (want %d), step %v, unavailable %v", f.From, from.Unix(), f.Step, f.Unavailable)
	}
	if c := f.Produced["t:orders"]; len(c.Cells) != 48 || c.Partial != nil || c.Na != "" {
		t.Fatalf("the topic: %+v", c)
	} else if v, ok := cellAt(c, 20); !ok || !closeTo(v, 10) {
		t.Errorf("a topic produced 10 msg/s: %v %v", v, ok)
	}
	if v, ok := cellAt(f.Read["g:billing"], 20); !ok || !closeTo(v, 5) {
		t.Errorf("billing read 5 msg/s: %v %v", v, ok)
	}
	billing := f.Lag["g:billing"]
	for i, want := range map[int]float64{0: 1000, 9: 1900, 12: 2200, 47: 5700} {
		if v, ok := cellAt(billing, i); !ok || !closeTo(v, want) {
			t.Errorf("billing lag at column %d: %v %v, want %v", i, v, ok, want)
		}
	}
	// analytics has its series for the last hour only: nothing before it, the 7 messages after.
	an := f.Lag["g:analytics"]
	if _, ok := cellAt(an, 10); ok {
		t.Errorf("analytics has a value before its series begins")
	}
	if v, ok := cellAt(an, 40); !ok || !closeTo(v, 7) {
		t.Errorf("analytics lag: %v %v", v, ok)
	}
	// A slot with nothing is a gap, not a zero: the lag of billing misses its two slots 50 and 55 minutes in.
	missing := 0
	for i := range billing.Cells {
		if billing.Cells[i] == nil {
			missing++
		}
	}
	if missing != 2 {
		t.Errorf("%d gaps in the lag of billing, want 2", missing)
	}

	// Cut into 12 columns of 4 slots: the rate is the mean, the lag the highest of the slots of a column.
	q12, _, _ := r.window(4*time.Hour, 12)
	var g curvesFlow
	r.get("/api/v1/clusters/demo/flow?topic=orders"+q12, &g)
	if v, ok := cellAt(g.Produced["t:orders"], 5); !ok || !closeTo(v, 10) {
		t.Errorf("mean of the slots: %v %v", v, ok)
	}
	if v, ok := cellAt(g.Lag["g:billing"], 3); !ok || !closeTo(v, 1000+float64(15)*100) { // slots 12 to 15
		t.Errorf("highest of the slots: %v %v", v, ok)
	}
	if g.Step != 1200 {
		t.Errorf("a column is 20 minutes: %v", g.Step)
	}

	// Not asked for: no curve, and a bad ask is refused.
	var plain curvesFlow
	r.get("/api/v1/clusters/demo/flow?topic=orders", &plain)
	if plain.Produced != nil || plain.Lag != nil || plain.From != 0 {
		t.Errorf("curves that nobody asked for: %+v", plain)
	}
	if status := r.get("/api/v1/clusters/demo/flow?series=1", nil); status != 400 {
		t.Errorf("series without cols: %d", status)
	}
}

// What a node adds up is weighted: a family adds up its topics, a family of groups its groups, a broker the share of each topic that it
// leads, so that the brokers together give what the topics produce.
func TestTheCurvesAreWeightedSums(t *testing.T) {
	// orders and clickstream are one family of two topics.
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    families:\n      rules:\n        - {match: '^(orders|clickstream)$', name: shop}\n")
	r.run(13)
	q, from, to := r.window(2*time.Hour, 24)
	for _, topic := range []string{"orders", "clickstream"} {
		rate := map[string]float64{"orders": 10, "clickstream": 3}[topic]
		r.seedProduction(topic, from.Add(-5*time.Minute), to, func(time.Time) float64 { return rate }, func(time.Time) bool { return false })
	}
	var f curvesFlow
	r.get("/api/v1/clusters/demo/flow?view=physical"+q, &f)
	if v, ok := cellAt(f.Produced["f:shop"], 10); !ok || !closeTo(v, 13) {
		t.Errorf("the family of two topics produces 10 + 3: %v %v", v, ok)
	}
	racks := 0.0
	for _, n := range f.Brokers {
		v, ok := cellAt(f.Produced[n.ID], 10)
		if !ok {
			t.Fatalf("%s: no value", n.ID)
		}
		racks += v
	}
	if !closeTo(racks, 13) {
		t.Errorf("the racks take in %v, want what the topics produce, 13", racks)
	}
	if len(f.Brokers) == 0 {
		t.Fatal("no broker")
	}
}

// pairsFlow is the flow of the group billing, which reads orders and, added here, clickstream: a node of two pairs.
func (r *rig) pairsFlow(members bool) diag.Flow {
	r.t.Helper()
	snap := r.c.coll.Latest()
	v := &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap}
	in, err := r.c.input(r.ctx, v)
	if err != nil {
		r.t.Fatal(err)
	}
	in.Lags = append(slices.Clone(in.Lags), diag.GroupLag{Group: "billing", Topic: "clickstream", Lag: 5, Rate: 1})
	return diag.BuildFlow(in, model.NewFamilies(r.c.Cfg.Families), diag.FlowQuery{Group: "billing", Members: members, Series: true})
}

// A slot of the lag of a node has a value only when every pair that existed then has a measure: a pair that is missing leaves a gap, a pair
// that appeared during the window did not exist before its first measure.
func TestASlotOfTheCurveNeedsEveryPairThatExisted(t *testing.T) {
	r := newRig(t)
	r.run(13)
	_, from, to := r.window(4*time.Hour, 48)
	slot := func(i int) time.Time { return from.Add(time.Duration(i) * 5 * time.Minute) }
	// billing on orders over the whole window but its slot 10; on clickstream from the slot 20, but its slot 30.
	r.seedRaw(collector.KindGroupLag, "billing|orders", from, to, func(t time.Time) (int64, bool) { return 1000, t != slot(10) })
	r.seedRaw(collector.KindGroupLag, "billing|clickstream", slot(20), to, func(t time.Time) (int64, bool) { return 200, t != slot(30) })
	curves, err := r.c.flowSeries(r.ctx, r.pairsFlow(false), seriesWindow{from: from.Unix(), to: to.Unix(), cols: 48})
	if err != nil || curves == nil {
		t.Fatalf("curves: %v %v", curves, err)
	}
	lag := curves.Lag["g:billing"]
	if lag.Partial != nil || len(lag.Cells) != 48 {
		t.Fatalf("the lag of billing: %+v", lag)
	}
	for i, want := range map[int]float64{0: 1000, 9: 1000, 11: 1000, 19: 1000, 20: 1200, 29: 1200, 31: 1200, 47: 1200} {
		if v, ok := cellAt(lag, i); !ok || !closeTo(v, want) {
			t.Errorf("column %d: %v %v, want %v", i, v, ok, want)
		}
	}
	for _, i := range []int{10, 30} { // a pair that is missing: a gap, not the sum of the others
		if _, ok := cellAt(lag, i); ok {
			t.Errorf("column %d has a value although a pair has none", i)
		}
	}
}

// A series that a curve already holds costs nothing more to the next: with the room of the request spent on the group, its members, which
// add up the same pairs, still have their curves.
func TestTheSeriesAlreadyTakenCostNothingMore(t *testing.T) {
	r := newRig(t)
	r.run(13)
	_, from, to := r.window(4*time.Hour, 48)
	r.seedRaw(collector.KindGroupLag, "billing|orders", from, to, func(time.Time) (int64, bool) { return 1000, true })
	r.seedRaw(collector.KindGroupLag, "billing|clickstream", from, to, func(time.Time) (int64, bool) { return 200, true })
	defer func(n, p, m int) { flowSeriesNodePairs, flowSeriesRequest, flowSeriesMinPartial = n, p, m }(flowSeriesNodePairs, flowSeriesRequest, flowSeriesMinPartial)
	flowSeriesRequest = 4 // the read and the lag of the two pairs of the group: nothing is left
	curves, err := r.c.flowSeries(r.ctx, r.pairsFlow(true), seriesWindow{from: from.Unix(), to: to.Unix(), cols: 48})
	if err != nil || curves == nil {
		t.Fatalf("curves: %v %v", curves, err)
	}
	if c := curves.Lag["g:billing"]; c.Na != "" || len(c.Cells) != 48 {
		t.Errorf("the group: %+v", c)
	}
	var member string
	for id := range curves.Lag {
		if strings.HasPrefix(id, "m:billing/") {
			member = id
		}
	}
	if member == "" {
		t.Fatalf("no curve for a member: %v", curves.Lag)
	}
	if c := curves.Lag[member]; c.Na != "" || c.Partial != nil || len(c.Cells) != 48 {
		t.Errorf("a member over the same pairs: %+v", c)
	}
}

// The answer is kept by what is drawn, not by the order of its series: two that change rank (the busiest first) are the same curve, and a
// weight, a series or the window that changes is another.
func TestTheKeyOfTheCurvesDoesNotFollowTheRank(t *testing.T) {
	w := seriesWindow{from: 1000, to: 5000, cols: 12}
	curve := func(parts ...diag.SeriesPart) []*curveReq {
		return []*curveReq{{id: "g:a", which: "read", of: len(parts), parts: parts}}
	}
	a, b := diag.SeriesPart{Key: "g|x", Weight: 1, Activity: 9}, diag.SeriesPart{Key: "g|y", Weight: 0.5, Activity: 4}
	swapped := []diag.SeriesPart{{Key: "g|y", Weight: 0.5, Activity: 11}, {Key: "g|x", Weight: 1, Activity: 9}}
	if curvesKey(w, curve(a, b), nil) != curvesKey(w, curve(swapped...), nil) {
		t.Error("two series that change rank are another answer")
	}
	if curvesKey(w, curve(a, b), nil) == curvesKey(w, curve(a, diag.SeriesPart{Key: "g|y", Weight: 0.25}), nil) {
		t.Error("a weight that changes is the same answer")
	}
	if curvesKey(w, curve(a, b), nil) == curvesKey(seriesWindow{from: 1000, to: 5300, cols: 12}, curve(a, b), nil) {
		t.Error("another window is the same answer")
	}
}

// A partition has its own series, kept 72 hours: a longer period says why it has none.
func TestAPartitionCurveIsKeptSeventyTwoHours(t *testing.T) {
	r := newRig(t)
	r.run(13)
	q, _, _ := r.window(2*time.Hour, 24)
	var f curvesFlow
	r.get("/api/v1/clusters/demo/flow?topic=orders"+q, &f)
	if c, ok := f.Produced["pa:orders/0"]; !ok || c.Na != "" {
		t.Errorf("a partition over 2 hours: %+v %v", c, ok)
	}
	q7, _, _ := r.window(7*24*time.Hour, 84)
	r.get("/api/v1/clusters/demo/flow?topic=orders"+q7, &f)
	if c := f.Produced["pa:orders/0"]; c.Na != curveOld || len(c.Cells) != 0 {
		t.Errorf("a partition over 7 days: %+v", c)
	}
	if c := f.Produced["t:orders"]; c.Na != "" {
		t.Errorf("the topic over 7 days has its curve: %+v", c)
	}
}

// A flow at a date in the past has its curves too, up to that date.
func TestTheCurvesOfAPastDate(t *testing.T) {
	r := newRig(t)
	r.run(40)
	now := r.clk.Now()
	at := now.Add(-5 * time.Minute)
	to := time.Unix(at.Unix()/300*300, 0).UTC()
	from := to.Add(-2 * time.Hour)
	r.seedProduction("orders", from.Add(-5*time.Minute), now, func(time.Time) float64 { return 10 }, func(time.Time) bool { return false })
	var f curvesFlow
	if status := r.get("/api/v1/clusters/demo/flow?topic=orders&series=1&cols=24&at="+strconv.Itoa(int(at.UnixMilli())), &f); status != 200 {
		t.Fatalf("flow at a date: %d", status)
	}
	if f.Live || f.From != to.Add(-24*time.Hour).Unix() {
		t.Errorf("live %v, from %d, want a period of 24 hours ending at the slot before the date", f.Live, f.From)
	}
	c := f.Produced["t:orders"]
	if len(c.Cells) != 24 {
		t.Fatalf("the topic: %+v", c)
	}
	// The last column is the one before the date: its measure is there, the later ones are not read.
	if v, ok := cellAt(c, 23); !ok || !closeTo(v, 10) {
		t.Errorf("the last column: %v %v", v, ok)
	}
}

// A flow polled again in the same slot of 5 minutes does not read the series again.
func TestTheCurvesAreKeptUntilTheNextSlot(t *testing.T) {
	r := newRig(t)
	r.run(13)
	q, from, to := r.window(time.Hour, 12)
	r.seedProduction("orders", from.Add(-5*time.Minute), to, func(time.Time) float64 { return 10 }, func(time.Time) bool { return false })
	var reads atomic.Int32
	r.c.foldSeries = func(ctx context.Context, kind string, keys []string, step int32, from, to int64, emit func(string, series.Block)) error {
		reads.Add(1)
		return r.c.coll.FoldSeries(ctx, kind, keys, step, from, to, emit)
	}
	var f curvesFlow
	r.get("/api/v1/clusters/demo/flow?topic=orders"+q, &f)
	first := reads.Load()
	if first == 0 {
		t.Fatal("nothing read")
	}
	r.clk.Advance(10 * time.Second)
	r.get("/api/v1/clusters/demo/flow?topic=orders"+q, &f)
	if reads.Load() != first || r.c.curves.hits == 0 {
		t.Errorf("read again: %d then %d, %d hits", first, reads.Load(), r.c.curves.hits)
	}
	// Another period, another answer.
	q2, _, _ := r.window(2*time.Hour, 12)
	r.get("/api/v1/clusters/demo/flow?topic=orders"+q2, &f)
	if reads.Load() == first {
		t.Error("a new period was not read")
	}
}

// A cluster that replays its past (sim_replay) has only a part of a window that ends now: the curves asked during the replay are not kept,
// the same window asked after it has them whole. They are kept from then on, once a reading is past the end of the window.
func TestTheCurvesAskedDuringAReplayAreNotKept(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    sim_replay: 2h\n    sim_speed: 120\n")
	step := func() { // a reading every 30 s of the replay
		r.c.coll.CollectTopology(r.ctx)
		r.c.coll.CollectOffsets(r.ctx)
		r.clk.Advance(250 * time.Millisecond)
	}
	to := r.clk.Now().Truncate(5 * time.Minute)
	q := "&series=1&cols=12&from=" + strconv.FormatInt(to.Add(-time.Hour).UnixMilli(), 10) + "&to=" + strconv.FormatInt(to.UnixMilli(), 10)
	filled := func() (n int) {
		var f curvesFlow
		if status := r.get("/api/v1/clusters/demo/flow?topic=orders"+q, &f); status != 200 {
			t.Fatalf("flow: %d", status)
		}
		for _, v := range f.Lag["g:billing"].Cells {
			if v != nil {
				n++
			}
		}
		return n
	}
	for r.c.clk.Now().Before(to.Add(-30 * time.Minute)) {
		step()
	}
	if n := filled(); n == 0 || n == 12 {
		t.Fatalf("halfway through the window: %d columns of 12, want a part of them", n)
	}
	// The clock has passed the window but not its last reading: the last slot is not over.
	for r.c.clk.Now().Before(to) {
		step()
	}
	r.c.curves.hits = 0
	filled()
	filled()
	if r.c.curves.hits != 0 {
		t.Error("kept before a reading past the end of the window")
	}
	for r.c.replaying() {
		step()
	}
	step()
	if n := filled(); n != 12 {
		t.Errorf("after the replay: %d columns of 12", n)
	}
	if filled(); r.c.curves.hits == 0 {
		t.Error("not kept once the window is read whole")
	}
}

// A flow whose series cannot be read is served without its curves, and says so.
func TestTheFlowIsServedWhenTheCurvesCannotBeRead(t *testing.T) {
	r := newRig(t)
	r.run(13)
	r.c.foldSeries = func(context.Context, string, []string, int32, int64, int64, func(string, series.Block)) error {
		return errors.New("the store does not answer")
	}
	q, _, _ := r.window(time.Hour, 12)
	var f curvesFlow
	if status := r.get("/api/v1/clusters/demo/flow?topic=orders"+q, &f); status != 200 || !f.Unavailable || f.Lag != nil || len(f.Groups) == 0 {
		t.Errorf("status %d, unavailable %v, lag %v, %d groups", status, f.Unavailable, f.Lag, len(f.Groups))
	}
}

// A group that reads too many topics has the curve of its busiest, and says so; what is past the bounds of the request says why it has
// none.
func TestAGroupThatReadsTooManyTopicsHasTheCurveOfTheBusiest(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: wide\n")
	r.run(13)
	q, _, _ := r.window(time.Hour, 12)
	var some curvesFlow
	r.get("/api/v1/clusters/demo/flow?group=ingest"+q, &some)
	c := some.Lag["g:ingest"]
	if c.Partial == nil || c.Partial.N != flowSeriesNodePairs || c.Partial.Of < 1000 || c.Na != "" {
		t.Errorf("the group that reads 2,000 topics: %+v", c.Partial)
	}
	// Under a request bound of 25 series, nothing of it fits: the node says why.
	defer func(n, p, m int) { flowSeriesNodePairs, flowSeriesRequest, flowSeriesMinPartial = n, p, m }(flowSeriesNodePairs, flowSeriesRequest, flowSeriesMinPartial)
	flowSeriesRequest = 25
	var capped curvesFlow
	r.get("/api/v1/clusters/demo/flow?group=ingest"+q, &capped)
	if c := capped.Lag["g:ingest"]; c.Na != curveCapped || len(c.Cells) != 0 {
		t.Errorf("a curve past the bound of the request: %+v", c)
	}
}

// A period of days reads more blocks of each series, so it reads fewer series: 1,000 over a day or less, 250 over 7 and 15 days.
func TestAPeriodOfDaysReadsFewerSeries(t *testing.T) {
	for span, want := range map[time.Duration]int{time.Hour: 1000, 24 * time.Hour: 1000, 7 * 24 * time.Hour: 250, 15 * 24 * time.Hour: 250} {
		w := seriesWindow{from: 0, to: int64(span / time.Second), cols: 90}
		if got := flowSeriesBound(w); got != want {
			t.Errorf("%v: %d series, want %d", span, got, want)
		}
	}
}
