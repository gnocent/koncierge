package clusters

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// A group is listed with its type and its protocol type; a broker that does not tell the type (before
// ListGroups v5) has classic groups only.
func TestAGroupRowCarriesItsTypeAndItsProtocolType(t *testing.T) {
	for _, c := range []struct{ typ, protocolType, wantType string }{
		{"classic", "consumer", "classic"},
		{"consumer", "consumer", "consumer"},
		{"share", "share", "share"},
		{"streams", "streams", "streams"},
		{"", "consumer", "classic"},
		{"", "", "classic"},
	} {
		o := summarizeGroup(&source.Group{Name: "g", Type: c.typ, ProtocolType: c.protocolType}, nil, nil)
		if o.Type != c.wantType || o.ProtocolType != c.protocolType {
			t.Errorf("type %q, protocol type %q: row says %q and %q", c.typ, c.protocolType, o.Type, o.ProtocolType)
		}
	}
}

// The filter on the type keeps the groups of one type, and the counts by type are those of every other
// filter on and the own one off; a group with no type is a classic one, in the filter and in the counts.
func TestTheGroupsAreFilteredAndCountedByType(t *testing.T) {
	rows := []groupOut{
		{Name: "a", Type: "classic", State: "Stable"},
		{Name: "b", Type: "", State: "Empty"}, // an old broker
		{Name: "c", Type: "consumer", State: "Stable"},
		{Name: "d", Type: "share", State: "Stable"},
		{Name: "e", Type: "share", State: "Empty"},
		{Name: "f", Type: "streams", State: "Stable"},
	}
	run := func(query string) (kept []string, c groupCounts) {
		t.Helper()
		f, err := groupFiltersOf(httptest.NewRequest(http.MethodGet, "/groups?"+query, nil))
		if err != nil {
			t.Fatalf("%q: %v", query, err)
		}
		c = newGroupCounts()
		for i := range rows {
			if f.keep(&rows[i], &c) {
				kept = append(kept, rows[i].Name)
			}
		}
		return kept, c
	}
	same := func(got, want []string) bool {
		if len(got) != len(want) {
			return false
		}
		for i := range got {
			if got[i] != want[i] {
				return false
			}
		}
		return true
	}

	kept, c := run("")
	if !same(kept, []string{"a", "b", "c", "d", "e", "f"}) {
		t.Errorf("no filter: %v", kept)
	}
	if want := map[string]int{"classic": 2, "consumer": 1, "share": 2, "streams": 1}; len(c.Type) != 4 || c.Type["classic"] != want["classic"] || c.Type["consumer"] != want["consumer"] || c.Type["share"] != want["share"] || c.Type["streams"] != want["streams"] {
		t.Errorf("counts by type: %v, want %v", c.Type, want)
	}

	for query, want := range map[string][]string{
		"type=classic":  {"a", "b"},
		"type=consumer": {"c"},
		"type=share":    {"d", "e"},
		"type=STREAMS":  {"f"},
	} {
		if kept, _ := run(query); !same(kept, want) {
			t.Errorf("%s: %v, want %v", query, kept, want)
		}
	}

	// The own filter is off in its counts: with type=share, the other types still say what they would give.
	_, c = run("type=share")
	if c.Type["classic"] != 2 || c.Type["share"] != 2 || c.Type["streams"] != 1 || c.Type["consumer"] != 1 {
		t.Errorf("counts by type with type=share: %v", c.Type)
	}
	// The other filters are on in the counts of the type, and the type is on in theirs.
	kept, c = run("type=share&state=Empty")
	if !same(kept, []string{"e"}) || c.Type["share"] != 1 || c.Type["classic"] != 1 || c.Type["consumer"] != 0 || c.Type["streams"] != 0 {
		t.Errorf("type=share&state=Empty: %v, counts %v", kept, c.Type)
	}
	_, c = run("type=share")
	if c.Coordination[diag.CoordCoordinated] != 2 || c.Activity[diag.ActivityInactive] != 2 {
		t.Errorf("the other counts keep the type on: %v %v", c.Coordination, c.Activity)
	}

	for _, bad := range []string{"type=basic", "type=consumer,share"} {
		if _, err := groupFiltersOf(httptest.NewRequest(http.MethodGet, "/groups?"+bad, nil)); err == nil {
			t.Errorf("%s: no error", bad)
		}
	}
}

// Through the API: the rows carry their type, the filter and the counts answer, and a value that is not a
// type is a 400. The simulator has classic groups only: no share group, no streams group.
func TestTheGroupsOfTheAPIAreFilteredByType(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: manual\n")
	r.run(50)
	const route = "/api/v1/clusters/demo/groups"
	get := func(query string) groupsWithCounts {
		t.Helper()
		var p groupsWithCounts
		if status := r.get(route+"?limit=10000&"+query, &p); status != 200 {
			t.Fatalf("GET %s?%s: %d", route, query, status)
		}
		return p
	}
	var raw struct {
		Counts struct {
			Type map[string]int `json:"type"`
		} `json:"counts"`
	}
	all := get("")
	if all.Total == 0 {
		t.Fatal("no group")
	}
	for _, g := range all.Items {
		if g.Type != "classic" {
			t.Errorf("%s: type %q", g.Name, g.Type)
		}
	}
	if status := r.get(route+"?limit=10000", &raw); status != 200 || raw.Counts.Type["classic"] != all.Total || len(raw.Counts.Type) != 4 || raw.Counts.Type["share"] != 0 {
		t.Errorf("counts by type: %d %v, %d groups", status, raw.Counts.Type, all.Total)
	}
	if got := get("type=classic"); got.Total != all.Total {
		t.Errorf("type=classic: %d of %d", got.Total, all.Total)
	}
	if got := get("type=share"); got.Total != 0 {
		t.Errorf("type=share: %d", got.Total)
	}
	if status := r.get(route+"?type=basic", nil); status != 400 {
		t.Errorf("type=basic: %d, want 400", status)
	}
}

// The sum and the partition most behind of a group are those of its pairs, whose ends keep the last known one of a partition
// without a leader; the readings of the snapshot, that lack it, say 0.
func TestAGroupWithAPartitionWithoutLeaderHasItsLastLag(t *testing.T) {
	g := &source.Group{Name: "app"}
	snap := &collector.Snapshot{Offsets: &source.OffsetsSample{
		End:     map[string]map[int32]int64{"t": {}},
		Commits: map[string]map[string]map[int32]int64{"app": {"t": {0: 100}}},
	}}
	o := summarizeGroup(g, snap, []diag.GroupLag{{Group: "app", Topic: "t", Lag: 50_000, LagMax: 50_000}})
	if o.Lag == nil || *o.Lag != 50_000 || o.LagMax == nil || *o.LagMax != 50_000 {
		t.Errorf("lag %v, max %v", o.Lag, o.LagMax)
	}
}
