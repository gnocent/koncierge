package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/config"
)

// The three readings answer what the routes answer, and restart_ready wants exactly one unit.
func TestVersionReadings(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(4)
	if out := b.run("versions", `{"cluster":"atelier","from":"-168h"}`); out["brokers"] == nil || out["groups"] == nil {
		t.Errorf("versions: %v", out)
	}
	out := b.run("restart_ready", `{"cluster":"atelier","broker":1}`)
	if out["unit"] == nil || out["ready"] == nil {
		t.Errorf("restart_ready: %v", out)
	}
	if out := b.run("leadership_away", `{"cluster":"atelier"}`); out == nil {
		t.Errorf("leadership_away: %v", out)
	}
	for _, bad := range []string{`{"cluster":"atelier"}`, `{"cluster":"atelier","broker":1,"rack":"r1"}`} {
		if _, err := b.cat.Run(context.Background(), b.env(operator), "restart_ready", json.RawMessage(bad)); err == nil {
			t.Errorf("restart_ready %s: accepted", bad)
		}
	}
}

// The plans of demotion and of return prepare, run nothing, refuse what a demotion is not, and are for operators.
func TestDemotionPlans(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n  - id: closed\n    sim: small\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(8)
	ctx := context.Background()
	bob := auth.User{Name: "bob", Role: auth.RoleReader}
	out := b.run("plan_demote", `{"cluster":"atelier","brokers":[1,2]}`)
	link, _ := out["link"].(string)
	if out["kind"] != "placement.leaders" || !strings.HasPrefix(link, "/c/atelier/operations?plan=") {
		t.Errorf("plan_demote: %v", out)
	}
	for _, bad := range []string{`{"cluster":"atelier"}`, `{"cluster":"atelier","brokers":[1],"topic":"orders"}`, `{"cluster":"atelier","brokers":[1],"balance":true}`} {
		if _, err := b.cat.Run(ctx, b.env(operator), "plan_demote", json.RawMessage(bad)); err == nil {
			t.Errorf("plan_demote %s: accepted", bad)
		}
	}
	if _, err := b.cat.Run(ctx, b.env(operator), "plan_demote_back", json.RawMessage(`{"cluster":"atelier"}`)); err == nil {
		t.Error("plan_demote_back without job: accepted")
	}
	// No job of that number: the preview of the API refuses, the tool does not invent a plan.
	if _, err := b.cat.Run(ctx, b.env(operator), "plan_demote_back", json.RawMessage(`{"cluster":"atelier","job":999,"ready_only":true}`)); err == nil {
		t.Error("plan_demote_back of an unknown job: accepted")
	}
	if _, err := b.cat.Run(ctx, b.env(bob), "plan_demote", json.RawMessage(`{"cluster":"atelier","brokers":[1]}`)); err == nil || !strings.Contains(err.Error(), "operator role required") {
		t.Errorf("plan_demote as a reader: %v", err)
	}
	if _, err := b.cat.Run(ctx, b.env(operator), "plan_demote", json.RawMessage(`{"cluster":"closed","brokers":[1]}`)); err == nil || !strings.Contains(err.Error(), "actions_disabled") {
		t.Errorf("plan_demote with actions off: %v", err)
	}
}
