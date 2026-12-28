package clusters

import (
	"fmt"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/config"
	"koncierge/internal/model"
)

// The first pattern that matches owns; what no team owns is counted by cluster and its names by the clusters that hold
// them; a cluster never read and one whose groups are not all listed are said.
func TestTheReachOfTheTeams(t *testing.T) {
	teams := model.NewTeams([]config.Team{{Name: "sales", Topics: []string{"^orders"}, Groups: []string{"^bill"}}, {Name: "late", Topics: []string{"^ord"}}})
	got := teamReachOf(teams, []ruleObjects{
		{Cluster: "a", Topics: []string{"orders", "pay-1", "pay-2"}, Groups: []string{"billing", "pay-1"}},
		{Cluster: "b", Topics: []string{"pay-2"}, GroupsIncomplete: true},
		{Cluster: "down", Unread: true},
	})
	want := "{[{sales [{a 1 1} {b 0 0}]} {late [{a 0 0} {b 0 0}]}] {[{a 2 1} {b 1 0}] [{pay-2 topic 2} {pay-1 group 1} {pay-1 topic 1}] 3} [down] [b] [] false}"
	if s := fmt.Sprint(*got); s != want {
		t.Errorf("%s", s)
	}
}

func TestTheSpreadKeepsFourNames(t *testing.T) {
	teams := model.NewTeams(nil)
	got := teamReachOf(teams, []ruleObjects{{Cluster: "a", Topics: []string{"e", "d", "c", "b", "a"}}})
	if len(got.None.Spread) != 4 || got.None.SpreadTotal != 5 || got.None.Spread[0].Name != "a" || len(got.Teams) != 0 {
		t.Errorf("%+v", got)
	}
}

// A hidden cluster is neither counted nor named.
func TestTheReachNamesNoHiddenCluster(t *testing.T) {
	r := ruleRig(t)
	r.addLocal("dora", auth.RoleNone, map[string]auth.Role{"a": auth.RoleReader})
	var out teamReach
	if status := r.must("dora", localPassword).fetch("GET", "/api/v1/teams/reach", nil, &out); status != 200 || !out.Partial {
		t.Fatalf("%d %+v", status, out)
	}
	if len(out.None.Clusters) != 1 || out.None.Clusters[0].ID != "a" || len(out.Unread) != 0 || len(out.Teams) != 2 {
		t.Errorf("%+v", out)
	}
}

// The counts of a cluster whose last reading is old say its date.
func TestTheReachDatesTheOldReadings(t *testing.T) {
	r := rigWith(t, "clusters:\n  - {id: demo, sim: small}\n")
	read := func() []any {
		var out map[string]any
		if status := r.get("/api/v1/teams/reach", &out); status != 200 {
			t.Fatal(status)
		}
		stale, ok := out["stale"].([]any)
		if !ok {
			t.Fatalf("stale: %v", out["stale"])
		}
		return stale
	}
	r.c.coll.CollectTopology(r.ctx)
	if s := read(); len(s) != 0 {
		t.Errorf("fresh: %v", s)
	}
	r.clk.Advance(staleAfter + time.Minute)
	s := read()
	if len(s) != 1 {
		t.Fatalf("old: %v", s)
	}
	if first := s[0].(map[string]any); first["id"] != "demo" || first["at"].(float64) <= 0 {
		t.Errorf("%v", first)
	}
}
