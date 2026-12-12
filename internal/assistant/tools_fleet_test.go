package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/auth"
)

// stubAPI answers the two reads of list_clusters: one cluster and its issues.
type stubAPI struct{ issues []map[string]any }

func (s stubAPI) Call(_ context.Context, _ auth.User, _, target string, _ any) (int, []byte, error) {
	var v any
	switch target {
	case "/api/v1/clusters":
		v = map[string]any{"items": []map[string]any{{"id": "prod", "name": "prod"}}}
	case "/api/v1/clusters/prod/issues":
		v = map[string]any{"items": s.issues}
	default:
		return 404, []byte(`{}`), nil
	}
	b, _ := json.Marshal(v)
	return 200, b, nil
}

// A cluster alone is never emptied by the bound of the answer: thirty problems
// with long names are cut to ten, and the rest is counted.
func TestListClustersAloneKeptWithLongNames(t *testing.T) {
	var issues []map[string]any
	for i := 0; i < 30; i++ {
		var items []map[string]any
		for j := 0; j < 2; j++ {
			items = append(items, map[string]any{"name": fmt.Sprintf("%02d-%d-%s", i, j, strings.Repeat("a-long-name.", 20))})
		}
		issues = append(issues, map[string]any{"id": fmt.Sprintf("i%02d", i), "kind": "under_min_isr", "severity": "warn", "total": 2, "items": items})
	}
	cat := New(stubAPI{issues})
	out, err := cat.Run(context.Background(), Env{User: operator}, "list_clusters", json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	var ans struct {
		Clusters []struct {
			ID       string
			Worst    []json.RawMessage
			NotList  int `json:"problems_not_listed"`
			Problems map[string]int
		}
		Cut  string
		Note string
	}
	if err := json.Unmarshal(out, &ans); err != nil {
		t.Fatal(err)
	}
	if len(ans.Clusters) != 1 || len(ans.Clusters[0].Worst) != 10 || ans.Clusters[0].NotList != 20 || ans.Cut != "" {
		t.Errorf("%d bytes: %d clusters, cut %q: %.300s", len(out), len(ans.Clusters), ans.Cut, out)
	}
	if strings.Contains(ans.Note, "all of them") {
		t.Errorf("note: %s", ans.Note)
	}
}

// fleetBench is a bench of clusters of three environments, read, with the memo of the home screen filled.
func fleetBench(t *testing.T) *bench {
	t.Helper()
	b := newBench(t, "clusters:\n  - {id: prod, sim: kafka4, environment: production}\n  - {id: dev, sim: small, environment: development}\n  - {id: none, sim: small}\n")
	b.collect(6)
	b.reg.FillFleet(context.Background())
	return b
}

// list_clusters says the state of each cluster, its problems by level apart from the risks to come, and filters on the
// environment and on a search; a cluster that was not read says so and is not given problems.
func TestListClustersSaysTheStateOfTheFleet(t *testing.T) {
	b := fleetBench(t)
	all, _ := b.run("list_clusters", `{}`)["clusters"].([]any)
	if len(all) != 3 {
		t.Fatalf("clusters: %v", all)
	}
	for _, c := range all {
		m := c.(map[string]any)
		lv, _ := m["levels"].(map[string]any)
		if m["state"] != "ok" || lv == nil {
			t.Errorf("%v: %v %v", m["id"], m["state"], m["levels"])
		}
	}
	if only := names(b.run("list_clusters", `{"environment":"development"}`)["clusters"], "id"); len(only) != 1 || only[0] != "dev" {
		t.Errorf("environment: %v", only)
	}
	if only := names(b.run("list_clusters", `{"environment":"none"}`)["clusters"], "id"); len(only) != 1 || only[0] != "none" {
		t.Errorf("no environment: %v", only)
	}
	if only := names(b.run("list_clusters", `{"q":"PRO"}`)["clusters"], "id"); len(only) != 1 || only[0] != "prod" {
		t.Errorf("search: %v", only)
	}
	// without a memo (nothing has made the pass yet) the fleet is being read, and the problems are those of the issues as ever
	cold := newBench(t, "clusters:\n  - {id: a, sim: small}\n")
	cold.collect(6)
	c := cold.run("list_clusters", `{}`)["clusters"].([]any)[0].(map[string]any)
	if c["state"] != "reading" || c["levels"] != nil || c["problems"] == nil {
		t.Errorf("cold: %v", c)
	}
}

// The state of the fleet is read from /fleet and /fleet/blocks alone: no call to /issues is made for a cluster, and the counts are
// one set, the levels, whose lines are those of the same memo.
func TestListClustersAsksNoIssues(t *testing.T) {
	b := fleetBench(t)
	rec := &recorder{inner: b.cat.api}
	b.cat.api = rec
	out := b.run("list_clusters", `{}`)
	var asked []string
	for _, c := range rec.calls {
		asked = append(asked, c.target)
	}
	for _, target := range asked {
		if strings.HasSuffix(target, "/issues") {
			t.Errorf("a call per cluster: %s", target)
		}
	}
	if !slices.ContainsFunc(asked, func(s string) bool { return strings.HasPrefix(s, "/api/v1/fleet?") || s == "/api/v1/fleet" }) || !slices.ContainsFunc(asked, func(s string) bool { return strings.HasPrefix(s, "/api/v1/fleet/blocks") }) {
		t.Errorf("calls: %v", asked)
	}
	for _, c := range out["clusters"].([]any) {
		m := c.(map[string]any)
		if m["problems"] != nil {
			t.Errorf("%v: a second set of counts: %v", m["id"], m["problems"])
		}
		lv := m["levels"].(map[string]any)
		listed := 0
		for _, w := range append(asList(m["worst"]), asList(m["risks"])...) {
			_ = w
			listed++
		}
		if n := int(lv["high"].(float64) + lv["medium"].(float64) + lv["low"].(float64) + lv["upcoming"].(float64)); n > 0 && listed == 0 && m["problems_not_listed"] == nil {
			t.Errorf("%v: %d counted and none listed: %v", m["id"], n, m)
		}
	}
}

func asList(v any) []any { l, _ := v.([]any); return l }

// next_actions gives the lines in the order of the home screen, each with its link, cut at limit.
func TestNextActionsInTheOrderOfTheScreen(t *testing.T) {
	b := fleetBench(t)
	out := b.run("next_actions", `{}`)
	acts, _ := out["actions"].([]any)
	if len(acts) < 3 || out["total"] == nil {
		t.Fatalf("%v", out)
	}
	prev := 0.0
	for i, a := range acts {
		m := a.(map[string]any)
		if m["rank"] != float64(i+1) || m["link"] == nil || m["level"] == nil {
			t.Errorf("line %d: %v", i, m)
		}
		_ = prev
	}
	if first := acts[0].(map[string]any); first["cluster"] != "prod" || first["environment"] != "production" {
		t.Errorf("the production comes first: %v", first)
	}
	if last := acts[len(acts)-1].(map[string]any); last["cluster"] == "prod" {
		t.Errorf("the production comes first, not last: %v", last)
	}
	if got := b.run("next_actions", `{"limit":2}`)["actions"].([]any); len(got) != 2 {
		t.Errorf("limit: %d", len(got))
	}
	for _, a := range b.run("next_actions", `{"environment":"development"}`)["actions"].([]any) {
		if a.(map[string]any)["cluster"] != "dev" {
			t.Errorf("environment: %v", a)
		}
	}
}
