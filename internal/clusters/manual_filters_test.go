package clusters

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"koncierge/internal/diag"
)

type groupsWithCounts struct {
	Total  int        `json:"total"`
	Items  []groupOut `json:"items"`
	Counts struct {
		Coordination map[string]int `json:"coordination"`
		Activity     map[string]int `json:"activity"`
	} `json:"counts"`
}

// The list of groups is filtered by how a group is coordinated and by whether it runs, and counts the
// groups by value of each, the other filters on.
func TestTheGroupsAreFilteredByCoordinationAndActivity(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: manual\n")
	r.run(50) // nightly-export stopped, legacy-loader never judged
	const route = "/api/v1/clusters/demo/groups"
	get := func(query string) groupsWithCounts {
		t.Helper()
		var p groupsWithCounts
		if status := r.get(route+"?limit=10000&"+query, &p); status != 200 {
			t.Fatalf("GET %s?%s: %d", route, query, status)
		}
		return p
	}
	names := func(p groupsWithCounts) []string {
		var out []string
		for _, g := range p.Items {
			out = append(out, g.Name)
		}
		return out
	}
	all := get("")
	manual := get("coordination=manual")
	if got, want := names(manual), []string{"fraud-feed", "ledger-sink", "legacy-loader", "nightly-export"}; !slices.Equal(got, want) || manual.Total != 4 {
		t.Errorf("coordination=manual: %v (total %d), want %v", got, manual.Total, want)
	}
	coordinated := get("coordination=coordinated")
	if coordinated.Total+manual.Total != all.Total || slices.ContainsFunc(coordinated.Items, func(g groupOut) bool { return g.Coordination != "" }) {
		t.Errorf("coordination=coordinated: %d of %d, %d manual", coordinated.Total, all.Total, manual.Total)
	}
	for activity, want := range map[string][]string{
		diag.ActivityInactive: {"nightly-export"},
		diag.ActivityUnknown:  {"legacy-loader"},
	} {
		if got := names(get("coordination=manual&activity=" + activity)); !slices.Equal(got, want) {
			t.Errorf("manual and %s: %v, want %v", activity, got, want)
		}
	}
	if got := names(get("coordination=manual&activity=active")); !slices.Equal(got, []string{"fraud-feed", "ledger-sink"}) {
		t.Errorf("manual and active: %v", got)
	}
	// A coordinated group runs when it has members, whatever Kafka's state says of it.
	for _, activity := range []string{"active", "inactive"} {
		for _, g := range get("coordination=coordinated&activity=" + activity).Items {
			if (g.Members > 0) != (activity == "active") {
				t.Errorf("coordinated %s: %s has %d members", activity, g.Name, g.Members)
			}
		}
	}
	if get("activity=unknown").Total != 1 {
		t.Errorf("unknown: only a manual group can be")
	}

	// The counts: by value, all of them present, the other filters on and the own one off.
	if all.Counts.Coordination["manual"] != 4 || all.Counts.Coordination["coordinated"] != coordinated.Total {
		t.Errorf("counts by coordination: %v", all.Counts.Coordination)
	}
	if a := all.Counts.Activity; a["active"]+a["inactive"]+a["unknown"] != all.Total || a["unknown"] != 1 {
		t.Errorf("counts by activity: %v, %d groups", a, all.Total)
	}
	m := get("coordination=manual&activity=inactive")
	if m.Counts.Coordination["manual"] != 1 || m.Counts.Coordination["coordinated"] == 0 {
		t.Errorf("counts by coordination with activity=inactive (own off): %v", m.Counts.Coordination)
	}
	if a := m.Counts.Activity; a["active"] != 2 || a["inactive"] != 1 || a["unknown"] != 1 {
		t.Errorf("counts by activity with coordination=manual (own off): %v", a)
	}
	if none := get("coordination=manual&state=Stable"); none.Total != 0 || none.Counts.Coordination["manual"] != 0 {
		t.Errorf("a filter on the state counts too: %+v", none.Counts)
	}

	// In a view at a date a manual group is not judged: unknown, and it still is manual.
	past := get(fmt.Sprintf("coordination=manual&activity=unknown&at=%d", t0.Add(8*time.Minute).UnixMilli()))
	if got := names(past); len(got) != 4 {
		t.Errorf("at a date, manual and unknown: %v", got)
	}
	refused := func(query string) {
		t.Helper()
		if status := r.get(route+"?"+query, nil); status != 400 {
			t.Errorf("GET %s?%s: %d, want 400", route, query, status)
		}
	}
	refused("coordination=both")
	refused("activity=sleeping")
}
