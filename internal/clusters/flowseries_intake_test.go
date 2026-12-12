package clusters

import (
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
)

// seedBilling gives the group billing, which reads orders (10 msg/s produced) and clickstream (3), commits of 5 and 1 msg/s.
func (r *rig) seedBilling(from, to time.Time) {
	r.t.Helper()
	none := func(time.Time) bool { return false }
	r.seedProduction("orders", from.Add(-5*time.Minute), to, func(time.Time) float64 { return 10 }, none)
	r.seedProduction("clickstream", from.Add(-5*time.Minute), to, func(time.Time) float64 { return 3 }, none)
	r.seedCommits("billing|orders", from.Add(-5*time.Minute), to, 5)
	r.seedCommits("billing|clickstream", from.Add(-5*time.Minute), to, 1)
}

// The curve of what a group has in front of it is the sum of what the topics of its pairs produce, set against what it reads.
func TestTheIntakeOfAGroupIsWhatItsTopicsProduce(t *testing.T) {
	r := newRig(t)
	r.run(13)
	_, from, to := r.window(2*time.Hour, 24)
	r.seedBilling(from, to)
	curves, err := r.c.flowSeries(r.ctx, r.pairsFlow(false), seriesWindow{from: from.Unix(), to: to.Unix(), cols: 24})
	if err != nil || curves == nil {
		t.Fatalf("curves: %v %v", curves, err)
	}
	in, rd := curves.Intake["g:billing"], curves.Read["g:billing"]
	if v, ok := cellAt(in, 10); !ok || !closeTo(v, 13) {
		t.Errorf("billing has in front of it 10 + 3: %v %v (%+v)", v, ok, in)
	}
	if v, ok := cellAt(rd, 10); !ok || !closeTo(v, 6) {
		t.Errorf("and reads 5 + 1: %v %v", v, ok)
	}
	if in.Na != "" || in.Partial != nil || len(in.Cells) != 24 {
		t.Errorf("the intake: %+v", in)
	}
	// A topic, which has no pair, has none; the topic curves are the same as without the intake.
	if _, ok := curves.Intake["t:orders"]; ok {
		t.Error("an intake for a topic")
	}
	if v, ok := cellAt(curves.Produced["t:orders"], 10); !ok || !closeTo(v, 10) {
		t.Errorf("the topic: %v %v", v, ok)
	}
	// A member has none, only its group does.
	members, err := r.c.flowSeries(r.ctx, r.pairsFlow(true), seriesWindow{from: from.Unix(), to: to.Unix(), cols: 24})
	if err != nil || members == nil {
		t.Fatal(err)
	}
	for id := range members.Intake {
		if id != "g:billing" {
			t.Errorf("an intake for %s", id)
		}
	}
}

// When the read curve of a group keeps its busiest pairs only, the intake keeps the same pairs.
func TestThePartialReadCurveHasTheSameIntake(t *testing.T) {
	r := newRig(t)
	r.run(13)
	_, from, to := r.window(2*time.Hour, 24)
	r.seedBilling(from, to)
	defer func(n, m int) { flowSeriesNodePairs, flowSeriesMinPartial = n, m }(flowSeriesNodePairs, flowSeriesMinPartial)
	flowSeriesNodePairs, flowSeriesMinPartial = 1, 1
	fl := r.pairsFlow(false)
	busiest := fl.Series()["g:billing"].Read[0].Key // "billing|<topic>"
	want := map[string]float64{"billing|orders": 10, "billing|clickstream": 3}[busiest]
	curves, err := r.c.flowSeries(r.ctx, fl, seriesWindow{from: from.Unix(), to: to.Unix(), cols: 24})
	if err != nil || curves == nil {
		t.Fatalf("curves: %v %v", curves, err)
	}
	if rd := curves.Read["g:billing"]; rd.Partial == nil || rd.Partial.N != 1 || rd.Partial.Of != 2 {
		t.Fatalf("the read curve: %+v", rd)
	}
	if v, ok := cellAt(curves.Intake["g:billing"], 10); !ok || !closeTo(v, want) {
		t.Errorf("the intake of %s: %v %v, want %v", busiest, v, ok, want)
	}
}

// A node that the request has no room for has none, never the curve of some of its pairs; a node with no read curve has none.
func TestTheIntakeHasNoRoomOrNoCurve(t *testing.T) {
	read := &curveReq{id: "g:a", which: "read", kind: collector.KindGroupCommit, parts: []diag.SeriesPart{{Key: "a|x", Weight: 1}, {Key: "a|y", Weight: 1}}}
	nodes := map[string]diag.NodeSeries{
		"g:a": {Read: read.parts, Intake: read.parts},
		"g:b": {Read: []diag.SeriesPart{{Key: "b|z", Weight: 1}}, Intake: []diag.SeriesPart{{Key: "b|z", Weight: 1}}}, // its read curve was not kept
	}
	c := &Cluster{}
	na := map[string]FlowCurve{}
	taken := map[string]bool{"group_commit\x00a|x": true, "group_commit\x00a|y": true}
	got := c.intakeReqs(nodes, []*curveReq{read}, taken, 10, na)
	if len(got) != 1 || got[0].id != "g:a" || len(got[0].parts) != 2 || got[0].kind != collector.KindTopicEnd || na["g:a"].Na != "" {
		t.Fatalf("room for two series: %+v %+v", got, na)
	}
	// Two topic series to take, one left of room.
	na = map[string]FlowCurve{}
	taken = map[string]bool{"group_commit\x00a|x": true, "group_commit\x00a|y": true}
	if got := c.intakeReqs(nodes, []*curveReq{read}, taken, 3, na); len(got) != 0 || na["g:a"].Na != curveCapped {
		t.Errorf("no room: %+v %+v", got, na)
	}
	// A topic read by a curve already taken costs nothing.
	na = map[string]FlowCurve{}
	taken = map[string]bool{"group_commit\x00a|x": true, "group_commit\x00a|y": true, "topic_end\x00x": true, "topic_end\x00y": true}
	if got := c.intakeReqs(nodes, []*curveReq{read}, taken, 4, na); len(got) != 1 {
		t.Errorf("series already taken: %+v %+v", got, na)
	}
	// A topic read by both pairs of a family counts for each.
	fam := &curveReq{id: "gf:a", which: "read", parts: []diag.SeriesPart{{Key: "a1|x", Weight: 1}, {Key: "a2|x", Weight: 1}}}
	got = c.intakeReqs(map[string]diag.NodeSeries{"gf:a": {Read: fam.parts, Intake: fam.parts}}, []*curveReq{fam}, map[string]bool{}, 10, map[string]FlowCurve{})
	if len(got) != 1 || len(got[0].parts) != 1 || got[0].parts[0].Key != "x" || got[0].parts[0].Weight != 2 {
		t.Errorf("a topic of two pairs: %+v", got)
	}
}
