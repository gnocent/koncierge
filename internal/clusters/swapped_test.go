package clusters

import (
	"testing"

	"koncierge/internal/diag"
)

// The preset swapped is the cluster that web/e2e/serve.sh and the demo serve for the problem cluster_changed: its id
// changes a few seconds after the start, the collector reads it, the problems say so and a preview of an action is
// refused with 409 cluster_changed. Nothing waits: the clock of the rig is the one of the simulator.
func TestThePresetSwappedServesClusterChanged(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: swapped\n    actions: {enabled: true}\n")
	r.run(1)
	var out issuesOut
	if status := r.get("/api/v1/clusters/demo/issues", &out); status != 200 || issue(out, diag.KindClusterChanged) != nil {
		t.Fatalf("before the change: %d %+v", status, out.Items)
	}
	body := actionBody{Kind: actTopicCreate, Topic: "fresh", Partitions: 1, Replication: 1}

	r.run(6) // 90 seconds of the simulator, three readings of the topology
	if status := r.get("/api/v1/clusters/demo/issues", &out); status != 200 {
		t.Fatalf("issues: %d", status)
	}
	is := issue(out, diag.KindClusterChanged)
	if is == nil || is.Severity != diag.Severe || is.ClusterChange == nil || is.ClusterChange.Expected == "" ||
		is.ClusterChange.Received == "" || is.ClusterChange.Expected == is.ClusterChange.Received {
		t.Fatalf("the problem: %+v", out.Items)
	}
	status, answer := r.post("/api/v1/clusters/demo/actions/plan", body)
	wantChanged(t, "plan", status, answer)
	if topo, _ := r.sim.Topology(r.ctx); topo.Topic("fresh") != nil {
		t.Fatal("the topic was created")
	}
}
