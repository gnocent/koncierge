package clusters

import (
	"fmt"
	"maps"
	"slices"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/source"
)

// usualFig is a usual figure as a pass keeps it.
func usualFig(now, usual float32) *usualRef {
	return &usualRef{val: usual, now: now, days: 7, hasNow: true}
}

// putPass gives the cluster the pass that the usual values are read from, as of now.
func (r *rig) putPass(topics, read map[string]*usualRef) {
	r.t.Helper()
	r.c.usual.mu.Lock()
	defer r.c.usual.mu.Unlock()
	r.c.usual.pass = &usualPass{at: r.clk.Now(), topics: topics, read: read, lag: map[string]*usualRef{}, p95: map[string]Usual{}}
	r.c.usual.tried = r.clk.Now()
}

// upstreamOf is the answer of the flow for the groups, and what it says upstream of each.
type upstreamAnswer struct {
	Live     bool                `json:"live"`
	Upstream map[string]Upstream `json:"upstream"`
	diag.Flow
}

// A group that reads under 70 % of its usual and a topic that produces at least 1.5 times its own are listed, with their figures;
// a topic at 1.2 times is not; a topic that the flow does not draw is listed and says so.
func TestTheUpstreamOfAGroupIsWhatDiffersFromItsUsual(t *testing.T) {
	r := newRig(t)
	r.run(13)
	r.putPass(
		map[string]*usualRef{"orders": usualFig(412, 268), "clickstream": usualFig(120, 100)},
		map[string]*usualRef{"billing": usualFig(183, 270), "analytics": usualFig(10, 10)},
	)
	var f upstreamAnswer
	if status := r.get("/api/v1/clusters/demo/flow?level=topics", &f); status != 200 || !f.Live {
		t.Fatalf("flow: %d", status)
	}
	up, ok := f.Upstream["g:billing"]
	if !ok || up.Slow < 0.67 || up.Slow > 0.69 || up.Read == nil || *up.Read != 183 || up.Usual == nil || *up.Usual != 270 {
		t.Fatalf("billing: %+v", f.Upstream)
	}
	if len(up.Topics) != 1 || up.Topics[0].Name != "orders" || up.Topics[0].Burst < 1.53 || up.Topics[0].Burst > 1.55 || up.Topics[0].Now != 412 || up.Topics[0].Usual != 268 || !up.Topics[0].Drawn {
		t.Errorf("billing topics: %+v", up.Topics)
	}
	// analytics reads like its usual, but orders, which it reads too, is in a burst.
	if a := f.Upstream["g:analytics"]; a.Slow != 0 || len(a.Topics) != 1 || a.Topics[0].Name != "orders" {
		t.Errorf("analytics: %+v", a)
	}
	// clickstream at 1.2: nothing for the group that reads it.
	if _, ok := f.Upstream["g:clickstream-agg"]; ok {
		t.Errorf("a topic at 1.2 times its usual: %+v", f.Upstream["g:clickstream-agg"])
	}
}

func TestNeitherASlowReadingNorABurstGivesNoEntry(t *testing.T) {
	r := newRig(t)
	r.run(13)
	r.putPass(
		map[string]*usualRef{"orders": usualFig(300, 268), "clickstream": usualFig(100, 100)},
		map[string]*usualRef{"billing": usualFig(200, 270), "analytics": usualFig(10, 10)}, // 74 %
	)
	var f upstreamAnswer
	r.get("/api/v1/clusters/demo/flow?level=topics", &f)
	if f.Upstream != nil {
		t.Errorf("nothing unusual: %+v", f.Upstream)
	}
	// No usual at all (the pass has no series): no field either.
	r.putPass(map[string]*usualRef{}, map[string]*usualRef{})
	r.get("/api/v1/clusters/demo/flow?level=topics", &f)
	if f.Upstream != nil {
		t.Errorf("no usual: %+v", f.Upstream)
	}
	// A usual that is lacking says nothing: no entry, no guess.
	r.putPass(map[string]*usualRef{"orders": {now: 900, hasNow: true, why: usualWhyHistory, age: 3}}, map[string]*usualRef{"billing": {now: 1, hasNow: true, why: usualWhyDays}})
	var g upstreamAnswer
	r.get("/api/v1/clusters/demo/flow?level=topics", &g)
	if g.Upstream != nil {
		t.Errorf("usual missing: %+v", g.Upstream)
	}
}

// The topics of a group are those it reads, drawn or not: a topic that the zoom leaves out is listed with Drawn false.
func TestAGapOfATopicThatIsNotDrawnIsListedAndSaysSo(t *testing.T) {
	r := newRig(t)
	r.run(13)
	snap := r.c.coll.Latest()
	v := &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap}
	in, err := r.c.input(r.ctx, v)
	if err != nil {
		t.Fatal(err)
	}
	in.Lags = append(slices.Clone(in.Lags), diag.GroupLag{Group: "billing", Topic: "clickstream", Lag: 5, Rate: 1})
	r.putPass(
		map[string]*usualRef{"orders": usualFig(412, 268), "clickstream": usualFig(480, 300)},
		map[string]*usualRef{"billing": usualFig(270, 270)},
	)
	fam := model.NewFamilies(r.c.Cfg.Families)
	f := diag.BuildFlow(in, fam, diag.FlowQuery{Topic: "orders"})
	up := r.c.upstreamGaps(v, in, f, diag.FlowQuery{Topic: "orders"})["g:billing"]
	if len(up.Topics) != 2 || up.Topics[0].Name != "clickstream" || up.Topics[0].Drawn || up.Topics[1].Name != "orders" || !up.Topics[1].Drawn {
		t.Errorf("the topics, the most in a burst first: %+v", up.Topics)
	}
	if up.Slow != 0 || up.Read != nil {
		t.Errorf("a group that reads as usual: %+v", up)
	}
	// With the filter, orders is read by a group in trouble only (analytics): billing is not drawn at all.
	tr := diag.BuildFlow(in, fam, diag.FlowQuery{Level: diag.LevelTopics, Trouble: true})
	if got := r.c.upstreamGaps(v, in, tr, diag.FlowQuery{Level: diag.LevelTopics, Trouble: true}); got["g:billing"].Topics != nil {
		t.Errorf("a group that is not drawn has no entry: %+v", got)
	}
	// The pass is read for live only: at a date nothing.
	past := &view{Live: false, At: v.At, Topology: v.Topology}
	if got := r.c.upstreamGaps(past, in, f, diag.FlowQuery{Topic: "orders"}); got != nil {
		t.Errorf("at a date: %+v", got)
	}
}

// A group that has stopped reads 0 of a usual that is positive: it is slow (the share is 0), and the answer says so; it is not a group
// that reads as usual.
func TestAGroupThatHasStoppedIsSlowAndNotAsUsual(t *testing.T) {
	r := newRig(t)
	r.run(13)
	r.putPass(
		map[string]*usualRef{"orders": usualFig(100, 100)},
		map[string]*usualRef{"billing": usualFig(0, 270), "analytics": usualFig(10, 10)},
	)
	var f upstreamAnswer
	if status := r.get("/api/v1/clusters/demo/flow?level=topics", &f); status != 200 || !f.Live {
		t.Fatalf("flow: %d", status)
	}
	up, ok := f.Upstream["g:billing"]
	if !ok || !up.IsSlow || up.Slow != 0 || up.Read == nil || *up.Read != 0 || up.Usual == nil || *up.Usual != 270 {
		t.Fatalf("a group that has stopped: %+v", f.Upstream)
	}
	if _, ok := f.Upstream["g:analytics"]; ok {
		t.Errorf("a group that reads as usual has no entry: %+v", f.Upstream["g:analytics"])
	}
}

// The topics that were looked at and left under the threshold are named (the nearest to it), the count of what was looked at is said,
// and a topic that is not drawn says what left it out: the fold, the search, the zoom.
func TestAGapNamesWhatWasLookedAtAndWhyATopicIsNotDrawn(t *testing.T) {
	r := newRig(t)
	r.run(13)
	snap := r.c.coll.Latest()
	v := &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap}
	in, err := r.c.input(r.ctx, v)
	if err != nil {
		t.Fatal(err)
	}
	// billing reads 40 more topics; the one in a burst is the least busy, so that the flow folds it.
	topo := *in.Topology
	topo.Topics = slices.Clone(in.Topology.Topics)
	in.Rates = maps.Clone(in.Rates)
	if in.Rates == nil {
		in.Rates = map[string]float64{}
	}
	in.Lags = slices.Clone(in.Lags)
	pass := map[string]*usualRef{"orders": usualFig(120, 100), "zz-burst": usualFig(412, 268)}
	for i := 0; i < 40; i++ {
		name := fmt.Sprintf("bulk-%02d", i)
		topo.Topics = append(topo.Topics, source.Topic{Name: name, Partitions: make([]source.Partition, 1)})
		in.Rates[name] = 50
		in.Lags = append(in.Lags, diag.GroupLag{Group: "billing", Topic: name, Lag: 1, Rate: 50})
		pass[name] = usualFig(50, 50)
	}
	topo.Topics = append(topo.Topics, source.Topic{Name: "zz-burst", Partitions: make([]source.Partition, 1)})
	in.Rates["zz-burst"] = 0.01
	in.Lags = append(in.Lags, diag.GroupLag{Group: "billing", Topic: "zz-burst", Lag: 0, Rate: 0.01})
	in.Topology = &topo
	r.putPass(pass, map[string]*usualRef{"billing": usualFig(270, 270)})
	fam := model.NewFamilies(r.c.Cfg.Families)
	q := diag.FlowQuery{Level: diag.LevelTopics}
	f := diag.BuildFlow(in, fam, q)
	up := r.c.upstreamGaps(v, in, f, q)["g:billing"]
	if len(up.Topics) != 1 || up.Topics[0].Name != "zz-burst" || up.Topics[0].Drawn || up.Topics[0].Why != "folded" {
		t.Errorf("a topic that the fold took: %+v", up.Topics)
	}
	if len(up.Below) != 1 || up.Below[0].Name != "orders" || up.Below[0].Ratio < 1.19 || up.Below[0].Ratio > 1.21 {
		t.Errorf("under the threshold, the nearest to it: %+v", up.Below)
	}
	read := map[string]bool{}
	for _, l := range in.Lags {
		if l.Group == "billing" {
			read[l.Topic] = true
		}
	}
	if up.Looked != len(read) || up.Looked < 41 {
		t.Errorf("looked at: %d, billing reads %d topics", up.Looked, len(read))
	}
	// A search that leaves it out, a zoom that does not hold it.
	q = diag.FlowQuery{Level: diag.LevelTopics, Search: "orders"}
	up = r.c.upstreamGaps(v, in, diag.BuildFlow(in, fam, q), q)["g:billing"]
	if len(up.Topics) != 1 || up.Topics[0].Drawn || up.Topics[0].Why != "search" {
		t.Errorf("a topic that the search leaves out: %+v", up.Topics)
	}
	q = diag.FlowQuery{Topic: "orders"}
	up = r.c.upstreamGaps(v, in, diag.BuildFlow(in, fam, q), q)["g:billing"]
	if len(up.Topics) != 1 || up.Topics[0].Drawn || up.Topics[0].Why != "zoom" {
		t.Errorf("a topic that the zoom leaves out: %+v", up.Topics)
	}
}
