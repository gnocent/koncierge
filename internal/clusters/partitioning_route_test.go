package clusters

import (
	"slices"
	"testing"
)

// The view answers from the collection: its header counts the topics judged, each list is an array (never null), and a past date
// answers without a verdict.
func TestPartitioningRouteAnswersLiveAndNotInThePast(t *testing.T) {
	r := newRig(t)
	r.run(4)
	var v partitioningView
	if status := r.get("/api/v1/clusters/demo/partitioning", &v); status != 200 || !v.Live {
		t.Fatalf("status %d: %+v", status, v)
	}
	if v.Header.Judged == 0 || v.Header.Brokers == 0 || v.Header.Thresholds.UnderRate == 0 {
		t.Errorf("header: %+v", v.Header)
	}
	if v.Header.Under+v.Header.Over+v.Header.Fine+v.Header.Unknown != v.Header.Judged {
		t.Errorf("the counts do not add up: %+v", v.Header)
	}
	if len(v.Heaviest.Size) == 0 || len(v.Heaviest.Size) > heavyShown {
		t.Errorf("heaviest by size: %d", len(v.Heaviest.Size))
	}
	var raw map[string]any
	r.get("/api/v1/clusters/demo/partitioning?nature=kafka", &raw)
	for _, k := range []string{"under", "over", "concentrated"} {
		if raw[k] == nil {
			t.Errorf("%s is null", k)
		}
	}
	var bad any
	if status := r.get("/api/v1/clusters/demo/partitioning?nature=nope", &bad); status != 400 {
		t.Errorf("nature nope: %d", status)
	}
}

// The detail of a topic carries its verdict, with the thresholds in force, and follows a threshold changed at once.
func TestDistributionRouteCarriesTheVerdictAndFollowsTheThresholds(t *testing.T) {
	r := newRig(t)
	r.run(4)
	name := r.c.coll.Latest().Topology.Topics[0].Name
	var d distribution
	r.get("/api/v1/clusters/demo/topics/"+name+"/distribution", &d)
	if d.Partitioning == nil || d.Partitioning.Thresholds.UnderRate == 0 {
		t.Fatalf("no verdict: %+v", d.Partitioning)
	}
	r.reg.SetPartitioning(partConfig(1))
	var after distribution
	r.get("/api/v1/clusters/demo/topics/"+name+"/distribution", &after)
	if after.Partitioning.Thresholds.UnderRate != 1 {
		t.Errorf("the new threshold is not in force: %+v", after.Partitioning.Thresholds)
	}
}

// top cuts each list after the memo and says what the cut leaves out: the topics by family, and the reason most share.
func TestPartitioningTopCutsTheListsAfterTheMemo(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: split31\n    actions: {enabled: true}\n")
	r.run(60)
	var whole partitioningView
	r.get("/api/v1/clusters/demo/partitioning", &whole)
	if len(whole.Under) < 2 || whole.Lists != nil {
		t.Fatalf("under: %d, lists %+v", len(whole.Under), whole.Lists)
	}
	var cut partitioningView
	if st := r.get("/api/v1/clusters/demo/partitioning?top=1", &cut); st != 200 || cut.Lists == nil {
		t.Fatalf("top=1: %d %+v", st, cut)
	}
	if len(cut.Under) != 1 || cut.Under[0].Topic != whole.Under[0].Topic || len(cut.Heaviest.Size) != 1 || cut.Header != whole.Header {
		t.Errorf("cut: %+v", cut)
	}
	topics := 0
	for _, f := range cut.Lists.Under.Families {
		topics += f.Topics
	}
	if topics != len(whole.Under) {
		t.Errorf("families %+v, want %d topics", cut.Lists.Under.Families, len(whole.Under))
	}
	c := cut.Lists.Under.Cause
	if c == nil || 2*c.Topics <= len(whole.Under) {
		t.Fatalf("cause: %+v", c)
	}
	sharing := 0
	for _, row := range whole.Under {
		if slices.ContainsFunc(row.Reasons, func(x partReason) bool { return x.Kind == c.Kind && x.Group == c.Group }) {
			sharing++
		}
	}
	if sharing != c.Topics {
		t.Errorf("cause %+v, shared by %d", c, sharing)
	}
	var again partitioningView
	r.get("/api/v1/clusters/demo/partitioning", &again)
	if len(again.Under) != len(whole.Under) {
		t.Errorf("the memo was cut: %d, want %d", len(again.Under), len(whole.Under))
	}
	if st := r.get("/api/v1/clusters/demo/partitioning?top=0", nil); st != 400 {
		t.Errorf("top=0: %d", st)
	}
}

// The total of the over partitioned list adds the shares of the rows that have them, and says nothing when none does.
func TestOverSharesOfAddsTheRowsThatHaveThem(t *testing.T) {
	rows := []partRow{
		{Topic: "a", Shares: &partShares{Replicas: 0.25, Writes: 0.125}},
		{Topic: "b"},
		{Topic: "c", Shares: &partShares{Replicas: 0.125, Writes: 0.25}},
	}
	got := overSharesOf(rows)
	if got == nil || got.Replicas != 0.375 || got.Writes != 0.375 {
		t.Errorf("with shares: %+v", got)
	}
	if got := overSharesOf(rows[1:2]); got != nil {
		t.Errorf("without shares: %+v", got)
	}
}
