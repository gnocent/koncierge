package clusters

import (
	"fmt"
	"slices"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/security"
)

type objectItem struct {
	Type string   `json:"type"`
	Name string   `json:"name"`
	Team string   `json:"team"`
	Rate *float64 `json:"rate"`
}

type objectsAnswer struct {
	Total  int            `json:"total"`
	Offset int            `json:"offset"`
	Counts map[string]int `json:"counts"`
	Teams  []struct {
		Name string `json:"name"`
		N    int    `json:"n"`
	} `json:"teams"`
	None       int          `json:"none"`
	Principals string       `json:"principals"`
	Items      []objectItem `json:"items"`
}

func objectsRig(t *testing.T) *rig {
	t.Helper()
	r := rigWith(t, "clusters:\n  - id: demo\n    sim: small\n")
	cfg, err := config.Parse([]byte(teamsYAML))
	if err != nil {
		t.Fatal(err)
	}
	r.reg.SetTeams(cfg.Teams)
	return r
}

func (a objectsAnswer) names() []string {
	var out []string
	for _, it := range a.Items {
		out = append(out, it.Type+":"+it.Name)
	}
	return out
}

func TestTeamObjectsFilterByTypeAndTeam(t *testing.T) {
	r := objectsRig(t)
	r.run(12)
	var all, topics, none, sales objectsAnswer
	for path, out := range map[string]*objectsAnswer{
		"":                  &all,
		"?type=topic":       &topics,
		"?team=-":           &none,
		"?team=sales&q=ORD": &sales,
	} {
		if status := r.get("/api/v1/clusters/demo/teams/objects"+path+sep(path)+"limit=1000", out); status != 200 {
			t.Fatalf("%q: %d", path, status)
		}
	}
	if all.Total != len(all.Items) || all.Counts["topic"] != 6 || all.Counts["group"] != 4 || all.Counts["principal"] == 0 || all.Principals != "ok" {
		t.Errorf("all: %d %v %s", all.Total, all.Counts, all.Principals)
	}
	if topics.Total != 6 || slices.ContainsFunc(topics.Items, func(it objectItem) bool {
		return it.Type != "topic"
	}) {
		t.Errorf("topics: %v", topics.names())
	}
	// The type does not change the counts of the types, and does not change the facet of the teams... except by itself.
	if topics.Counts["group"] != 4 || topics.Counts["topic"] != 6 {
		t.Errorf("a type filter changes the counts of the types: %v", topics.Counts)
	}
	for _, it := range none.Items {
		if it.Team != "" {
			t.Errorf("team=-: %+v", it)
		}
	}
	// A team filter does not change the facet of the teams, and does change the counts of the types.
	if len(sales.Teams) != 2 || sales.Teams[0].Name != "sales" || sales.Teams[1].Name != "payments" {
		t.Fatalf("facet: %+v", sales.Teams)
	}
	if !slices.Equal(sales.names(), []string{"topic:orders", "principal:User:orders-consumer", "principal:User:orders-producer"}) || sales.Counts["group"] != 0 || sales.Counts["topic"] != 1 || sales.Counts["principal"] != 2 {
		t.Errorf("sales + q: %v %v", sales.names(), sales.Counts)
	}
	// With the same q but any team, the facet counts orders for sales alone (the type facet is the all).
	var q objectsAnswer
	r.get("/api/v1/clusters/demo/teams/objects?q=orders&team=payments&limit=1000", &q)
	if q.Teams[0].Name != "sales" || q.Teams[0].N == 0 || q.Total != 0 && q.Items[0].Team != "payments" {
		t.Errorf("facet of the teams with another team asked: %+v", q.Teams)
	}
	var onlyTopics objectsAnswer
	r.get("/api/v1/clusters/demo/teams/objects?type=topic&limit=1000", &onlyTopics)
	sum := onlyTopics.None
	for _, tc := range onlyTopics.Teams {
		sum += tc.N
	}
	if sum != 6 || onlyTopics.None != 3 {
		t.Errorf("facet of the teams under type=topic: %+v none %d", onlyTopics.Teams, onlyTopics.None)
	}
}

func sep(path string) string {
	if path == "" {
		return "?"
	}
	return "&"
}

func TestTeamObjectsSortPaginateAndRates(t *testing.T) {
	r := objectsRig(t)
	r.run(12)
	var byRate objectsAnswer
	r.get("/api/v1/clusters/demo/teams/objects?type=topic&limit=1000", &byRate)
	for i := 1; i < len(byRate.Items); i++ {
		a, b := byRate.Items[i-1], byRate.Items[i]
		if a.Rate == nil || b.Rate == nil || *a.Rate < *b.Rate {
			t.Fatalf("the greatest rate first: %+v then %+v", a, b)
		}
	}
	var byName, page2 objectsAnswer
	r.get("/api/v1/clusters/demo/teams/objects?type=topic&sort=name&limit=1000", &byName)
	if !slices.IsSortedFunc(byName.Items, func(a, b objectItem) int {
		return compareObjects(teamObject{Name: a.Name}, teamObject{Name: b.Name}, "name", false)
	}) {
		t.Errorf("by name: %v", byName.names())
	}
	r.get("/api/v1/clusters/demo/teams/objects?type=topic&sort=name&limit=2&offset=2", &page2)
	if page2.Total != 6 || page2.Offset != 2 || len(page2.Items) != 2 || page2.Items[0].Name != byName.Items[2].Name || page2.Items[1].Name != byName.Items[3].Name {
		t.Errorf("page 2: %+v", page2)
	}
	var desc objectsAnswer
	r.get("/api/v1/clusters/demo/teams/objects?type=topic&sort=name&desc=true&limit=1000", &desc)
	if desc.Items[0].Name != byName.Items[len(byName.Items)-1].Name {
		t.Errorf("desc: %v", desc.names())
	}
	// A principal has no rate.
	var principals objectsAnswer
	r.get("/api/v1/clusters/demo/teams/objects?type=principal&limit=1000", &principals)
	for _, it := range principals.Items {
		if it.Rate != nil {
			t.Errorf("a rate for a principal: %+v", it)
		}
	}
	if status := r.get("/api/v1/clusters/demo/teams/objects?type=nope", nil); status != 400 {
		t.Errorf("invalid type: %d", status)
	}
	if status := r.get("/api/v1/clusters/demo/teams/objects?sort=nope", nil); status != 400 {
		t.Errorf("invalid sort: %d", status)
	}
}

func TestTeamObjectsWithoutACLs(t *testing.T) {
	r := objectsRig(t)
	// ACLs that cannot be read: the accounts alone, and the state says so.
	r.run(12)
	r.c.src = &refusingRead{Source: r.c.src, err: fmt.Errorf("describe: %w", security.ErrDenied)}
	var denied objectsAnswer
	if status := r.get("/api/v1/clusters/demo/teams/objects?type=principal", &denied); status != 200 || denied.Principals != "denied" || denied.Total != 0 {
		t.Errorf("denied: %d %+v", status, denied)
	}
}
