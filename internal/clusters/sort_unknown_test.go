package clusters

import (
	"testing"

	"koncierge/internal/sim"
)

// unknownRig is a cluster with a group whose rate is not measured yet (created just now): the route /groups?sort=rate
// reddens if the line of the table of the unknowns of handlers_groups.go goes (checked by removing it).
func unknownRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	r.run(8)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "zz-fresh", Partitions: 1, RF: 3, Messages: 10}); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "zz-fresh-g", Topics: []string{"zz-fresh"}, Behaviour: sim.Stopped, Lag: 3}); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectTopology(r.ctx)
	return r
}

// An unknown figure comes after the known ones in both directions, never as a 0.
func TestUnknownRateOfAGroupSortsLastInBothDirections(t *testing.T) {
	r := unknownRig(t)
	for _, desc := range []string{"", "&desc=true"} {
		var out struct {
			Items []groupOut `json:"items"`
		}
		if status := r.get("/api/v1/clusters/demo/groups?limit=500&sort=rate"+desc, &out); status != 200 {
			t.Fatalf("status %d", status)
		}
		var names []string
		for _, g := range out.Items {
			names = append(names, g.Name)
		}
		if n := len(out.Items); n < 2 || out.Items[n-1].Name != "zz-fresh-g" || !out.Items[n-1].RateUnknown {
			t.Errorf("desc=%q: the group of unknown rate is not last: %v", desc, names)
		}
	}
}
