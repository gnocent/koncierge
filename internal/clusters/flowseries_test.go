package clusters

import (
	"context"
	"errors"
	"fmt"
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
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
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
	Behind      map[string]FlowCurve `json:"behind_series"`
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

// With series=1 the flow serves the age of its consumer groups beside their other curves, and none without it.
func TestTheFlowServesTheAgeOfItsGroups(t *testing.T) {
	r := newRig(t)
	r.run(13)
	q, from, to := r.window(4*time.Hour, 48)
	r.seedRaw(collector.KindGroupBehind, "billing", from, to, func(time.Time) (int64, bool) { return 90, true })
	var f curvesFlow
	if status := r.get("/api/v1/clusters/demo/flow?level=topics"+q, &f); status != 200 {
		t.Fatalf("flow: %d", status)
	}
	if v, ok := cellAt(f.Behind["g:billing"], 20); !ok || v != 90 {
		t.Errorf("billing: %v %v, %+v", v, ok, f.Behind)
	}
	var without curvesFlow
	if status := r.get("/api/v1/clusters/demo/flow?level=topics", &without); status != 200 || without.Behind != nil {
		t.Errorf("not asked: %d %+v", status, without.Behind)
	}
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
	flowSeriesRequest = 5 // the age of the group, then the read and the lag of its two pairs: nothing is left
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

// A window that ends at a date still to come has only a part of its slots: it is not kept, the same link has all of them once the date is there.
func TestTheCurvesOfADateToComeAreNotKept(t *testing.T) {
	r := newRig(t)
	r.run(40)
	to := r.clk.Now().Add(20 * time.Minute).Truncate(5 * time.Minute)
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
	early := filled()
	if early == 0 {
		t.Fatal("no column before the date: the case says nothing")
	}
	r.run(100)
	if r.clk.Now().Before(to) {
		t.Fatalf("the clock is at %s, before %s", r.clk.Now(), to)
	}
	if late := filled(); late <= early {
		t.Errorf("%d columns before the date, %d after it: the first answer was served again", early, late)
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

// seedPartition writes a series of a partition at its step of a minute, in its blocks of an hour, from from to to, the minutes
// that f leaves out missing.
func (r *rig) seedPartition(kind, key string, from, to time.Time, f func(t time.Time) (int64, bool)) {
	r.t.Helper()
	buf := series.NewBuffer(collector.StepCoarse, 3600)
	var blocks []store.SeriesBlock
	put := func(keyed []series.Keyed) {
		for _, k := range keyed {
			blocks = append(blocks, store.SeriesBlock{Key: k.Key, Start: k.Start, Step: collector.StepCoarse, Data: k.Data})
		}
	}
	for t := from; t.Before(to); t = t.Add(time.Minute) {
		if v, ok := f(t); ok {
			buf.Add(key, t.Unix(), v)
		}
		put(buf.Finished())
	}
	put(append(buf.Finished(), buf.Dirty()...))
	if err := r.c.hist.PutSeries(r.ctx, kind, blocks); err != nil {
		r.t.Fatal(err)
	}
}

// The curves of a member are the sums of those of the partitions it holds: what their positions move on a second, and their lag. A
// column where one of them has no measure has none, and a member past what a request reads says why.
func TestTheCurveOfAMemberAddsUpItsPartitions(t *testing.T) {
	r := newRig(t)
	r.run(13)
	q, from, to := r.window(4*time.Hour, 48)
	var f curvesFlow
	r.get("/api/v1/clusters/demo/flow?group=billing&members=1"+q, &f)
	var members []diag.FlowNode
	for _, m := range f.Members {
		if m.Group == "billing" && len(m.Assigned) > 0 {
			members = append(members, m)
		}
	}
	if len(members) < 2 {
		t.Fatalf("billing has %d members with partitions", len(members))
	}
	// The member of rank i reads i+1 msg/s on each of its partitions and is (i+1)*100 late on each. One partition of the first
	// misses the column 10.
	gap := func(t time.Time) bool {
		return !t.Before(from.Add(50*time.Minute)) && t.Before(from.Add(55*time.Minute))
	}
	for i, m := range members {
		for j, key := range m.Assigned {
			position := func(t time.Time) int64 { return 1_000_000 + int64(i+1)*int64(t.Sub(from).Seconds()) }
			holed := i == 0 && j == 0
			r.seedPartition(collector.KindCommit, "billing|"+key, from.Add(-5*time.Minute), to, func(t time.Time) (int64, bool) {
				return position(t), !holed || !gap(t)
			})
			r.seedPartition(collector.KindEnd, key, from.Add(-5*time.Minute), to, func(t time.Time) (int64, bool) {
				return position(t) + int64(i+1)*100, true
			})
		}
	}
	// Another window, so that the answer kept of the first is not served.
	q, _, _ = r.window(4*time.Hour, 24)
	var g curvesFlow
	r.get("/api/v1/clusters/demo/flow?group=billing&members=1"+q, &g)
	for i, m := range members {
		n := float64(len(m.Assigned) * (i + 1))
		if v, ok := cellAt(g.Read[m.ID], 3); !ok || !closeTo(v, n) {
			t.Errorf("%s reads %v %v, want %v", m.ID, v, ok, n)
		}
		if v, ok := cellAt(g.Lag[m.ID], 3); !ok || !closeTo(v, 100*n) {
			t.Errorf("%s is late %v %v, want %v", m.ID, v, ok, 100*n)
		}
	}
	// Columns of a slot of a minute: the hole has no value, rather than the sum of the other partitions.
	curves, err := r.c.flowSeries(r.ctx, r.pairsFlow(true), seriesWindow{from: from.Unix(), to: to.Unix(), cols: 240})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cellAt(curves.Lag[members[0].ID], 52); ok {
		t.Errorf("a partition without a measure, and the member has a lag")
	}
	if v, ok := cellAt(curves.Lag[members[0].ID], 49); !ok || !closeTo(v, 100*float64(len(members[0].Assigned))) {
		t.Errorf("the column before the hole: %v %v", v, ok)
	}
	old := heatMaxRead
	heatMaxRead = 0
	t.Cleanup(func() { heatMaxRead = old })
	q, _, _ = r.window(4*time.Hour, 12)
	var capped curvesFlow
	r.get("/api/v1/clusters/demo/flow?group=billing&members=1"+q, &capped)
	if c := capped.Lag[members[0].ID]; c.Na != curveCapped || len(c.Cells) != 0 {
		t.Errorf("past what a request reads: %+v", c)
	}
}

// The series of the partitions are kept 72 hours: over a longer window a member says so, like a partition, instead of columns
// without a value.
func TestTheCurveOfAMemberIsNotReadPastWhatIsKept(t *testing.T) {
	r := newRig(t)
	r.run(13)
	to := time.Now().Truncate(5 * time.Minute)
	for hours, want := range map[int]string{73: curveOld, 72: ""} {
		curves, err := r.c.flowSeries(r.ctx, r.pairsFlow(true), seriesWindow{from: to.Add(-time.Duration(hours) * time.Hour).Unix(), to: to.Unix(), cols: 48})
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for id, c := range curves.Read {
			if !strings.HasPrefix(id, "m:") {
				continue
			}
			n++
			if c.Na != want || curves.Lag[id].Na != want {
				t.Errorf("%d hours, %s: read %q, lag %q, want %q", hours, id, c.Na, curves.Lag[id].Na, want)
			}
		}
		if n == 0 {
			t.Fatalf("%d hours: no member has a curve", hours)
		}
	}
}

// What the curves of the members of a group of 2,000 partitions cost, 24 h of series at 1 min stored, in 96 columns, and what
// the flow costs without them.
func TestFlowMemberCurvesAtScale(t *testing.T) {
	if testing.Short() {
		t.Skip("fills 24 h of 2,000 partitions")
	}
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "big", Partitions: 2000, RF: 3, RateMsgsPerSec: 2000}); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "big-reader", Topics: []string{"big"}, Members: 30}); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	q, from, to := r.window(24*time.Hour, 96)
	for p := range int32(2000) {
		key := source.PartitionKey("big", p)
		end := func(t time.Time) int64 { return int64(t.Sub(from).Seconds()) * int64(1+p%7) }
		r.seedPartition(collector.KindEnd, key, from, to, func(t time.Time) (int64, bool) { return end(t), true })
		r.seedPartition(collector.KindCommit, "big-reader|"+key, from, to, func(t time.Time) (int64, bool) { return end(t) - int64(p%50), true })
	}
	for _, query := range []string{"", q} {
		var f curvesFlow
		start := time.Now()
		status := r.get("/api/v1/clusters/demo/flow?group=big-reader&members=1"+query, &f)
		t.Logf("2,000 partitions x 96 columns, series %v: %v", query != "", time.Since(start).Round(time.Millisecond))
		if status != 200 {
			t.Fatalf("status %d", status)
		}
		if query == "" {
			continue
		}
		drawn := 0
		for _, m := range f.Members {
			if _, ok := cellAt(f.Lag[m.ID], 48); ok {
				drawn++
			}
		}
		if drawn != 30 {
			t.Errorf("%d members with a lag curve, want 30: %d members", drawn, len(f.Members))
		}
	}
}

// A consumer group node has the age of what it has left to read, the highest of each column, from its own series; a
// column without a measure has none, and a family of groups has no curve.
func TestTheCurvesHoldTheAgeOfTheGroups(t *testing.T) {
	r := newRig(t)
	r.run(13)
	to := time.Unix(r.clk.Now().Unix()/300*300, 0).UTC()
	from := to.Add(-4 * time.Hour)
	r.seedRaw(collector.KindGroupBehind, "billing", from, to, func(t time.Time) (int64, bool) {
		slot := int64(t.Sub(from) / (5 * time.Minute))
		return 60 + slot, slot != 4 && slot != 5 // the third column of 10 minutes has nothing
	})
	in := diag.Input{Topology: r.topology(), Lags: []diag.GroupLag{{Group: "billing", Topic: "orders"}}}
	w := seriesWindow{from: from.Unix(), to: to.Unix(), cols: 24}
	for _, level := range []string{diag.LevelTopics, diag.LevelFamilies} {
		f := diag.BuildFlow(in, model.NewFamilies(r.c.Cfg.Families), diag.FlowQuery{Level: level, Series: true})
		got, err := r.c.flowSeries(r.ctx, f, w)
		if err != nil {
			t.Fatal(err)
		}
		if level == diag.LevelFamilies {
			if len(got.Behind) != 0 {
				t.Errorf("families: %+v", got.Behind)
			}
			continue
		}
		c := got.Behind["g:billing"]
		for col, want := range map[int]float64{0: 61, 1: 63, 23: 107} {
			if v, ok := cellAt(c, col); !ok || v != want {
				t.Errorf("column %d: %v %v, want %v", col, v, ok, want)
			}
		}
		if v, ok := cellAt(c, 2); ok {
			t.Errorf("not measured is not 0: %v", v)
		}
	}
}

// The curves of age are kept room for before any other: three consumer groups of 2,000 topics fill the request, not them.
func TestTheAgeOfTheGroupsIsNotCrowdedOut(t *testing.T) {
	r := newRig(t)
	r.run(13)
	to := time.Unix(r.clk.Now().Unix()/300*300, 0).UTC()
	topo := &source.Topology{}
	var lags []diag.GroupLag
	for i := range 2000 {
		name := fmt.Sprintf("t%04d", i)
		topo.Topics = append(topo.Topics, source.Topic{Name: name, Partitions: make([]source.Partition, 1)})
		for _, g := range []string{"a", "b", "c"} {
			lags = append(lags, diag.GroupLag{Group: g, Topic: name})
		}
	}
	topo.Groups = []source.Group{{Name: "a"}, {Name: "b"}, {Name: "c"}}
	topo.Sort()
	f := diag.BuildFlow(diag.Input{Topology: topo, Lags: lags}, model.NewFamilies(r.c.Cfg.Families), diag.FlowQuery{Level: diag.LevelTopics, Series: true})
	got, err := r.c.flowSeries(r.ctx, f, seriesWindow{from: to.Add(-4 * time.Hour).Unix(), to: to.Unix(), cols: 24})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"g:a", "g:b", "g:c"} {
		if c, ok := got.Behind[id]; !ok || c.Na != "" {
			t.Errorf("%s: %v %+v", id, ok, c)
		}
	}
}

// Under a zoom on a topic, the age of a consumer group is that of its reading of the topic, and says so; else of the
// whole group.
func TestTheAgeUnderATopicIsThatOfThePair(t *testing.T) {
	r := newRig(t)
	r.run(13)
	q, from, to := r.window(4*time.Hour, 48)
	r.seedRaw(collector.KindGroupBehind, "billing", from, to, func(time.Time) (int64, bool) { return 10800, true })
	r.seedRaw(collector.KindGroupPairBehind, "billing|orders", from, to, func(time.Time) (int64, bool) { return 5, true })
	for zoom, want := range map[string]struct {
		age   float64
		topic string
	}{"level=topics": {10800, ""}, "topic=orders": {5, "orders"}} {
		var f curvesFlow
		if status := r.get("/api/v1/clusters/demo/flow?"+zoom+q, &f); status != 200 {
			t.Fatalf("flow: %d", status)
		}
		c := f.Behind["g:billing"]
		if v, ok := cellAt(c, 20); !ok || v != want.age || c.Topic != want.topic {
			t.Errorf("%s: %v %v, %+v", zoom, v, ok, c)
		}
	}
}
