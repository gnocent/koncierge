package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/config"
)

// remedies: the list answers from the last pass and prepares nothing; with a code and an item it prepares that one gesture, through
// the preview of the API, and gives the link that opens it; a reader gets the list and no link.
func TestRemediesListsAndPreparesOnDemand(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: late\n    sim: retard\n    actions: {enabled: true}\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(8)
	b.reg.FillFleet(context.Background())
	ctx := context.Background()

	var issues struct {
		Items []struct{ ID string }
	}
	b.apiGet("/clusters/late/issues", &issues)
	var issue, code, item string
	var list map[string]any
	for _, it := range issues.Items {
		if strings.Contains(it.ID, ":") && !strings.HasPrefix(it.ID, "retention") && !strings.HasPrefix(it.ID, "stopped") && !strings.HasPrefix(it.ID, "growing") && !strings.HasPrefix(it.ID, "group_") {
			continue
		}
		out := b.run("remedies", `{"cluster":"late","issue":"`+it.ID+`"}`)
		for _, e := range out["entries"].([]any) {
			m := e.(map[string]any)
			if objs, _ := m["objects"].([]any); len(objs) > 0 && objs[0].(map[string]any)["ready"] == true && code == "" {
				issue, code, item, list = it.ID, m["code"].(string), objs[0].(map[string]any)["item"].(string), out
			}
		}
	}
	if code == "" {
		t.Fatalf("no problem of the preset has a gesture ready: %v", issues.Items)
	}
	for _, e := range list["entries"].([]any) {
		m := e.(map[string]any)
		if s, _ := m["text"].(string); s == "" || s == m["code"] {
			t.Errorf("the entry %v has no sentence", m["code"])
		}
	}
	if n := len(b.cat.plans.plans); n != 0 {
		t.Fatalf("the list prepared %d plans", n)
	}
	if strings.Contains(mustJSON(list), "?plan=") {
		t.Errorf("a link in the list: %v", list)
	}

	// One gesture: one plan, and a link that opens it.
	args := `{"cluster":"late","issue":"` + issue + `","code":"` + code + `","item":"` + item + `"}`
	out := b.run("remedies", args)
	link, _ := out["link"].(string)
	if !strings.HasPrefix(link, "/c/late/") || !strings.Contains(link, "?plan=") || out["note"] == nil {
		t.Fatalf("gesture: %v", out)
	}
	if n := len(b.cat.plans.plans); n != 1 {
		t.Errorf("%d plans kept, want one", n)
	}

	// A reader reads the list and cannot have a gesture prepared.
	reader := auth.User{Name: "rita", Role: auth.RoleReader}
	if _, err := b.cat.Run(ctx, b.env(reader), "remedies", json.RawMessage(`{"cluster":"late","issue":"`+issue+`"}`)); err != nil {
		t.Errorf("a reader lists: %v", err)
	}
	if out, err := b.cat.Run(ctx, b.env(reader), "remedies", json.RawMessage(args)); err == nil && strings.Contains(string(out), "?plan=") {
		t.Errorf("a link for a reader: %s", out)
	}

	// The catalog of a kind, no figures; nothing without issue or kind; an unknown kind.
	cat := b.run("remedies", `{"problem_kind":"leaders_not_preferred"}`)
	if len(cat["entries"].([]any)) != 2 {
		t.Errorf("catalog: %v", cat)
	}
	for _, bad := range []string{`{}`, `{"problem_kind":"nope"}`, `{"cluster":"late","issue":"nope"}`, `{"problem_kind":"disk_full","code":"x"}`} {
		if _, err := b.cat.Run(ctx, b.env(operator), "remedies", json.RawMessage(bad)); err == nil {
			t.Errorf("%s: no error", bad)
		}
	}
}
