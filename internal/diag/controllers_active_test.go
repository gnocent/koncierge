package diag

import (
	"slices"
	"testing"
)

func activeKinds(in Input) []Issue {
	var out []Issue
	for _, iss := range Issues(in) {
		if iss.Kind == KindControllersActive {
			out = append(out, iss)
		}
	}
	return out
}

// One active controller is the normal state, none says nothing (no agent, or none read): only two or more are a problem.
func TestControllersActiveNeedsTwoOrMore(t *testing.T) {
	topo := quorumAt(1, []int32{1, 2, 3}, map[int32]int64{2: 1_800_000_000_000 - 1000, 3: 1_800_000_000_000 - 1000})
	for name, ids := range map[string][]int32{"none": nil, "one": {2}} {
		if got := activeKinds(Input{Topology: topo, ActiveControllers: ids}); len(got) != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
	got := activeKinds(Input{Topology: topo, ActiveControllers: []int32{3, 1}})
	if len(got) != 1 {
		t.Fatalf("two: %+v", got)
	}
	iss := got[0]
	if iss.ID != "controllers_active" || iss.Severity != Severe || iss.Total != 2 || len(iss.Items) != 2 || iss.Items[0].Name != "1" || iss.Items[1].Name != "3" || !slices.Equal(iss.Focus.Brokers, []int32{1, 3}) {
		t.Errorf("%+v", iss)
	}
}

// A node that the current topology no longer has (the controller that fell) is not counted, whatever the reading says.
func TestControllersActiveIgnoresNodesOutOfTheTopology(t *testing.T) {
	topo := quorumAt(1, []int32{1, 2, 3}, map[int32]int64{2: 1_800_000_000_000 - 1000, 3: 1_800_000_000_000 - 1000})
	topo.Brokers = topo.Brokers[1:] // 1 is gone
	if got := activeKinds(Input{Topology: topo, ActiveControllers: []int32{1, 2}}); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	if got := activeKinds(Input{Topology: topo, ActiveControllers: []int32{2, 3}}); len(got) != 1 {
		t.Errorf("%+v", got)
	}
}
