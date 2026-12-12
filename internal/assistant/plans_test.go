package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/config"
)

func planID(t *testing.T, link string) string {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil || u.Query().Get("plan") == "" {
		t.Fatalf("link without a plan: %s", link)
	}
	return u.Query().Get("plan")
}

func TestPlans(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n  - id: closed\n    sim: small\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(8)
	ctx := context.Background()
	var lagBefore struct{ Summary struct{ Lag int64 } }
	b.apiGet("/clusters/atelier/groups/analytics", &lagBefore)

	// Each tool returns the preview and the link of the page of its object.
	cases := []struct{ tool, args, page string }{
		{"plan_move", `{"cluster":"atelier","topic":"orders","from":[1],"partitions":[0,1,2,3,4,5]}`, "/c/atelier/t/orders"},
		{"plan_move", `{"cluster":"atelier","from":[1],"parts":[{"topic":"hot-events","partitions":[0,1]},{"topic":"orders","partitions":[0,1,2,3]}]}`, "/c/atelier/t/hot-events"},
		{"plan_move", `{"cluster":"atelier","broker":2,"drain":true,"rate_mib":20}`, "/c/atelier/b/2"},
		{"plan_move", `{"cluster":"atelier","broker":3,"to":[4,5,6]}`, "/c/atelier/b/3"},
		{"plan_rebalance", `{"cluster":"atelier","criteria":[{"name":"replicas","tolerance_pct":5},{"name":"leaders"}]}`, "/c/atelier"},
		{"plan_leaders", `{"cluster":"atelier","balance":true}`, "/c/atelier"},
		{"plan_leaders", `{"cluster":"atelier","topic":"hot-events"}`, "/c/atelier/t/hot-events"},
		{"plan_offsets_reset", `{"cluster":"atelier","group":"analytics","to":"latest"}`, "/c/atelier/g/analytics"},
		{"plan_offsets_reset", `{"cluster":"atelier","group":"analytics","to":"-1h","topics":["orders"],"partitions":[0,1]}`, "/c/atelier/g/analytics"},
	}
	for _, c := range cases {
		out := b.run(c.tool, c.args)
		link, _ := out["link"].(string)
		if !strings.HasPrefix(link, c.page+"?plan=") {
			t.Errorf("%s %s: link %s", c.tool, c.args, link)
			continue
		}
		// The plan kept is what the form takes, and the API previews the same.
		var kept prepared
		code, raw, _ := b.srv.Call(ctx, operator, "GET", "/api/v1/assistant/plans/"+planID(t, link), nil)
		if code != 200 || json.Unmarshal(raw, &kept) != nil || kept.Cluster != "atelier" || kept.Kind != out["kind"] {
			t.Errorf("%s: kept %d %s", c.tool, code, raw)
			continue
		}
		var again struct {
			Kind  string
			After struct {
				Partitions int
				Bytes      int64
			}
			Changes []json.RawMessage
		}
		code, raw, _ = b.srv.Call(ctx, operator, "POST", "/api/v1/clusters/atelier/actions/plan", kept.Body)
		json.Unmarshal(raw, &again)
		if code != 200 || again.Kind != out["kind"] {
			t.Errorf("%s: preview again %d %s", c.tool, code, raw)
		}
		if n, ok := out["copies_moved"].(float64); ok && (int(n) != again.After.Partitions || int64(out["bytes_copied"].(float64)) != again.After.Bytes) {
			t.Errorf("%s: %v copies, %v bytes; the API says %d, %d", c.tool, n, out["bytes_copied"], again.After.Partitions, again.After.Bytes)
		}
		if n, ok := out["positions_changed"].(float64); ok && int(n) != len(again.Changes) {
			t.Errorf("%s: %v positions; the API says %d", c.tool, n, len(again.Changes))
		}
	}
	reset := b.run("plan_offsets_reset", `{"cluster":"atelier","group":"analytics","to":"latest"}`)
	if reset["messages_skipped"].(float64) <= 0 {
		t.Errorf("reset to latest of a group behind: %v", reset)
	}
	drain := b.run("plan_move", `{"cluster":"atelier","broker":2,"drain":true}`)
	var kept prepared
	_, raw, _ := b.srv.Call(ctx, operator, "GET", "/api/v1/assistant/plans/"+planID(t, drain["link"].(string)), nil)
	json.Unmarshal(raw, &kept)
	if kept.Body["kind"] != "placement.drain" || kept.Body["rate"].(float64) != defaultMiB*mib {
		t.Errorf("drain kept: %v", kept.Body)
	}

	// Several topics in one job: the body keeps both entries, the plan names both, the link carries the plan.
	two := b.run("plan_move", `{"cluster":"atelier","from":[1],"parts":[{"topic":"hot-events","partitions":[1,0]},{"topic":"orders","partitions":[0,1,2,3]}]}`)
	var many prepared
	_, raw, _ = b.srv.Call(ctx, operator, "GET", "/api/v1/assistant/plans/"+planID(t, two["link"].(string)), nil)
	json.Unmarshal(raw, &many)
	if enc, _ := json.Marshal(many.Body["parts"]); string(enc) != `[{"partitions":[0,1],"topic":"hot-events"},{"partitions":[0,1,2,3],"topic":"orders"}]` || many.Body["topic"] != nil || many.Body["only"] != nil {
		t.Errorf("parts kept: %v", many.Body)
	}
	if !strings.Contains(fmt.Sprint(two["target"]), "hot-events/0-1") || !strings.Contains(fmt.Sprint(two["target"]), "orders/0-3") {
		t.Errorf("plan of two topics: %v", two)
	}

	// Nothing ran: no job, the group where it stood, no action in the journal.
	var moves struct{ Items []json.RawMessage }
	b.apiGet("/clusters/atelier/moves", &moves)
	var lagAfter struct{ Summary struct{ Lag int64 } }
	b.apiGet("/clusters/atelier/groups/analytics", &lagAfter)
	entries, _ := b.st.Audits(ctx, 100, 0)
	for _, e := range entries {
		if strings.HasPrefix(e.Action, "action.") {
			t.Errorf("an action ran: %+v", e)
		}
	}
	if len(moves.Items) != 0 || lagAfter.Summary.Lag < lagBefore.Summary.Lag {
		t.Errorf("something moved: %d jobs, lag %d then %d", len(moves.Items), lagBefore.Summary.Lag, lagAfter.Summary.Lag)
	}

	// A plan is its author's, for an hour; a reader prepares none; a cluster
	// closed to actions refuses them.
	bob := auth.User{Name: "bob", Role: auth.RoleReader}
	id := planID(t, drain["link"].(string))
	if code, _, _ := b.srv.Call(ctx, bob, "GET", "/api/v1/assistant/plans/"+id, nil); code != 404 {
		t.Errorf("another person's plan: %d", code)
	}
	if _, err := b.cat.Run(ctx, b.env(bob), "plan_leaders", json.RawMessage(`{"cluster":"atelier"}`)); err == nil || !strings.Contains(err.Error(), "operator role required") {
		t.Errorf("reader: %v", err)
	}
	if _, err := b.cat.Run(ctx, b.env(operator), "plan_leaders", json.RawMessage(`{"cluster":"closed"}`)); err == nil || !strings.Contains(err.Error(), "actions_disabled") {
		t.Errorf("closed cluster: %v", err)
	}
	for args, msg := range map[string]string{
		`{"cluster":"atelier","topic":"orders"}`: "from is required",
		`{"cluster":"atelier"}`:                  "topic (with from), parts or broker",
		`{"cluster":"atelier","from":[1],"parts":[{"topic":"orders","partitions":[]}]}`:                                      "no partition chosen for orders",
		`{"cluster":"atelier","from":[1],"parts":[{"topic":"orders"}]}`:                                                      "no partition chosen for orders",
		`{"cluster":"atelier","from":[1],"topic":"orders","parts":[{"topic":"orders","partitions":[0]}]}`:                    "parts replaces topic",
		`{"cluster":"atelier","parts":[{"topic":"orders","partitions":[0]}]}`:                                                "from is required with parts",
		`{"cluster":"atelier","broker":3,"parts":[{"topic":"orders","partitions":[0]}]}`:                                     "parts replaces broker",
		`{"cluster":"atelier","broker":3,"drain":true,"parts":[{"topic":"orders","partitions":[0]}]}`:                        "parts replaces broker",
		`{"cluster":"atelier","topic":"orders","from":[1],"partitions":[]}`:                                                  "partitions is empty: leave it out for the whole topic",
		`{"cluster":"atelier","from":[1],"parts":[{"topic":"orders","partitions":[0]},{"topic":"orders","partitions":[1]}]}`: "named twice",
	} {
		if _, err := b.cat.Run(ctx, b.env(operator), "plan_move", json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: %v", args, err)
		}
	}
	b.clk.Advance(planLife + time.Minute)
	if code, _, _ := b.srv.Call(ctx, operator, "GET", "/api/v1/assistant/plans/"+id, nil); code != 404 {
		t.Errorf("plan past its life: %d", code)
	}
}

// The summary of a rebalance gives, when there is one, what a tolerance twice
// as wide would copy; a plan that has none, or a drain, says nothing of it.
func TestPlanRebalanceSaysALooserTolerance(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(8)
	out := b.run("plan_rebalance", `{"cluster":"atelier"}`)
	looser, _ := out["looser"].(map[string]any)
	if looser == nil || looser["criterion"] != "disk" || looser["tolerance"] != 20.0 {
		t.Fatalf("looser: %v", out["looser"])
	}
	if looser["partitions"].(float64) >= out["copies_moved"].(float64) || looser["bytes"].(float64) >= out["bytes_copied"].(float64) {
		t.Errorf("a looser plan of %v copies, %v bytes, against %v, %v", looser["partitions"], looser["bytes"], out["copies_moved"], out["bytes_copied"])
	}
	if out := b.run("plan_rebalance", `{"cluster":"atelier","criteria":[{"name":"leaders"}]}`); out["looser"] != nil {
		t.Errorf("leaders only: %v", out["looser"])
	}
	if out := b.run("plan_move", `{"cluster":"atelier","broker":2,"drain":true}`); out["looser"] != nil {
		t.Errorf("drain: %v", out["looser"])
	}
}

// No tool of the catalogue executes: every name says what it reads or
// prepares.
func TestNoToolExecutes(t *testing.T) {
	for _, tool := range New(nil).Tools() {
		for _, word := range []string{"execute", "run", "apply", "delete", "create"} {
			if strings.Contains(tool.Name, word) {
				t.Errorf("tool %s", tool.Name)
			}
		}
	}
}
