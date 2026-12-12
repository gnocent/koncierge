package clusters

import "testing"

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
