package clusters

import (
	"fmt"
	"slices"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/diag"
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

func TestFamiliesSayTheirTeam(t *testing.T) {
	r := objectsRig(t)
	r.run(8)
	type family struct {
		Name       string              `json:"name"`
		Topics     int                 `json:"topics"`
		TopicState string              `json:"topic_state"`
		States     map[string]int      `json:"states"`
		Readers    []diag.FamilyReader `json:"readers"`
		Team       string              `json:"team"`
		Teams      int                 `json:"teams"`
	}
	var all struct {
		Groups int      `json:"groups"`
		Items  []family `json:"items"`
	}
	r.get("/api/v1/clusters/demo/families?limit=1000", &all)
	if len(all.Items) == 0 || all.Groups == 0 {
		t.Fatalf("%+v", all)
	}
	owned := 0
	for _, f := range all.Items {
		n := 0
		for _, c := range f.States {
			n += c
		}
		if n != f.Topics || f.TopicState == "" || f.Readers == nil {
			t.Errorf("%s: %+v", f.Name, f)
		}
		if f.Team != "" {
			owned++
			if f.Teams != 1 {
				t.Errorf("%s: team %s of %d", f.Name, f.Team, f.Teams)
			}
		}
	}
	if owned == 0 {
		t.Errorf("no family has a team: %+v", all.Items)
	}
	state := all.Items[0].TopicState
	var some struct {
		Groups int      `json:"groups"`
		Total  int      `json:"total"`
		Items  []family `json:"items"`
	}
	r.get("/api/v1/clusters/demo/families?limit=1000&state="+state, &some)
	if some.Total == 0 || some.Groups != all.Groups {
		t.Errorf("state=%s: %+v", state, some)
	}
	for _, f := range some.Items {
		if f.TopicState != state {
			t.Errorf("state=%s keeps %s %s", state, f.Name, f.TopicState)
		}
	}
	if status := r.get("/api/v1/clusters/demo/families?state=nothing", &some); status != 400 {
		t.Errorf("unknown state: %d", status)
	}
}

func TestTeamObjectsTakeSeveralTypesAndTeams(t *testing.T) {
	r := objectsRig(t)
	r.run(12)
	for query, total := range map[string]int{
		"type=topic,group":                          10,
		"type=topic&team=sales,payments":            3,
		"type=topic&team=sales&team=-":              5,
		"type=topic&team=-":                         3,
		"type=topic&team=sales&team=no%2Csuch,team": 2,
	} {
		var out objectsAnswer
		if status := r.get("/api/v1/clusters/demo/teams/objects?"+query, &out); status != 200 || out.Total != total {
			t.Errorf("%s: %d, %d objects, want %d", query, status, out.Total, total)
		}
	}
	if status := r.get("/api/v1/clusters/demo/teams/objects?type=topic,broker", nil); status != 400 {
		t.Errorf("an unknown type: %d", status)
	}
	if got := askedTeams([]string{"a,b"}, []string{"a,b"}); len(got) != 1 || !got["a,b"] {
		t.Errorf("a name with a comma: %v", got)
	}
}

func TestTeamObjectsSortByWhatToDo(t *testing.T) {
	r := objectsRig(t)
	r.run(12)
	var out objectsAnswer
	r.get("/api/v1/clusters/demo/teams/objects?sort=todo&type=topic,group&limit=1000", &out)
	for i := 1; i < len(out.Items); i++ {
		if out.Items[i-1].Team != "" && out.Items[i].Team == "" {
			t.Errorf("what no team owns first: %v", out.names())
		}
	}
	age := func(n int64) *int64 { return &n }
	old, young := teamObject{Name: "z", AgeS: age(9)}, teamObject{Name: "a", AgeS: age(1)}
	big, undated := teamObject{Name: "y", Bytes: age(5)}, teamObject{Name: "b"}
	all := []teamObject{undated, big, young, old}
	slices.SortFunc(all, func(a, b teamObject) int { return compareObjects(a, b, "todo", false) })
	if all[0].Name != "z" || all[1].Name != "a" || all[2].Name != "y" {
		t.Errorf("age, then size, then name: %+v", all)
	}
}

func TestTeamObjectsSayTheirRuleAndTheirFigures(t *testing.T) {
	r := objectsRig(t)
	r.run(12)
	var out struct {
		Items []teamObject `json:"items"`
	}
	r.get("/api/v1/clusters/demo/teams/objects?team=sales&limit=1000", &out)
	seen := map[string]teamObject{}
	for _, o := range out.Items {
		seen[o.Type] = o
		if o.Rule == "" {
			t.Errorf("a rule took it: %+v", o)
		}
	}
	if tp := seen[objTopic]; tp.Bytes == nil || tp.Partitions == 0 || tp.Level == "" || tp.Links == nil {
		t.Errorf("a topic: %+v", tp)
	}
	if g := seen[objGroup]; g.Level == "" || g.Links == nil || *g.Links == 0 {
		t.Errorf("a group: %+v", g)
	}
	if p := seen[objPrincipal]; p.Level != "" || p.Links != nil {
		t.Errorf("an account: %+v", p)
	}
}

func TestFamiliesSayWhatTheyMissed(t *testing.T) {
	r := objectsRig(t)
	type family struct {
		Name        string   `json:"name"`
		Rate        *float64 `json:"rate"`
		RatePartial bool     `json:"rate_partial"`
		ReadPartial bool     `json:"read_partial"`
	}
	var got struct {
		Items []family `json:"items"`
	}
	// One reading: no rate is measured yet, and none is a 0.
	r.run(1)
	r.get("/api/v1/clusters/demo/families?limit=1000", &got)
	if len(got.Items) == 0 {
		t.Fatal("no family")
	}
	for _, f := range got.Items {
		if f.Rate != nil || !f.RatePartial {
			t.Errorf("unmeasured %s: %+v", f.Name, f)
		}
	}
	r.run(8)
	got.Items = nil
	r.get("/api/v1/clusters/demo/families?limit=1000", &got)
	for _, f := range got.Items {
		if f.Rate == nil || f.RatePartial {
			t.Errorf("measured %s: %+v", f.Name, f)
		}
	}
}
