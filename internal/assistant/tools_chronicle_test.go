package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

// The chronicle read through the tool follows the right of the person (arbitrage 7): the operator gets the gesture of the journal,
// the reader neither the gesture, nor the entry number, nor the author drawn from the journal; the same call by both, in both orders.
func TestChronicleToolGesturesByRole(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(8)
	ctx := context.Background()
	if err := b.srv.Store().Audit(ctx, "s.martin", "action.topic.config", "atelier/orders", map[string]any{"secret": "x"}); err != nil {
		t.Fatal(err)
	}
	reader := auth.User{Name: "rita", Role: auth.RoleReader}
	args := json.RawMessage(`{"cluster":"atelier","object":"topic","name":"orders","near":true,"from":"-2h"}`)
	before := json.RawMessage(`{"cluster":"atelier","object":"topic","name":"orders","before":"now","back":"2h"}`)
	for _, order := range [][]auth.User{{operator, reader}, {reader, operator}} {
		for _, a := range []json.RawMessage{args, before} {
			for _, u := range order {
				out, err := b.cat.Run(ctx, b.env(u), "chronicle", a)
				if err != nil {
					t.Fatalf("%s: %v", u.Name, err)
				}
				s, op := string(out), u.Role == auth.RoleOperator
				if has := strings.Contains(s, `"gesture"`); has != op || strings.Contains(s, `"gestures":true`) != op {
					t.Errorf("%s: gesture %v, right to see it %v: %s", u.Name, has, op, s)
				}
				if !op && (strings.Contains(s, "audit_id") || strings.Contains(s, "s.martin") || strings.Contains(s, "secret")) {
					t.Errorf("%s: gets what the journal holds: %s", u.Name, s)
				}
			}
		}
	}
	if _, err := b.cat.Run(ctx, b.env(operator), "chronicle", json.RawMessage(`{"cluster":"atelier","object":"topic"}`)); err == nil {
		t.Error("a topic without a name is refused")
	}
	if _, err := b.cat.Run(ctx, b.env(operator), "chronicle", json.RawMessage(`{"cluster":"nope","object":"cluster"}`)); err == nil {
		t.Error("an unknown cluster answered")
	}
}

// annotations are read by every role, as written; plan_annotation prepares the link of the form filled and writes nothing.
func TestAnnotationsToolAndPlan(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	ctx := context.Background()
	now := b.clk.Now().UnixMilli()
	if _, err := b.srv.Store().AddAnnotation(ctx, store.Annotation{Cluster: "atelier", Nature: store.AnnotationChange, Scope: "topic", Name: "orders",
		From: now - 3600_000, Text: "partitions raised by hand", Ref: "INC-1", Author: "anne", Created: now, Updated: now}); err != nil {
		t.Fatal(err)
	}
	for _, u := range []auth.User{operator, {Name: "rita", Role: auth.RoleReader}} {
		out, err := b.cat.Run(ctx, b.env(u), "annotations", json.RawMessage(`{"cluster":"atelier"}`))
		if err != nil || !strings.Contains(string(out), "partitions raised by hand") || !strings.Contains(string(out), "INC-1") {
			t.Errorf("%s: %s %v", u.Name, out, err)
		}
	}
	out := b.run("plan_annotation", `{"cluster":"atelier","nature":"note","scope":"group","name":"billing","from":"-1h","text":"paused on purpose","ref":"T-9"}`)
	link, _ := out["link"].(string)
	if !strings.Contains(link, "/c/atelier/") || !strings.Contains(link, "annotate=1") || !strings.Contains(link, "scope=group") || !strings.Contains(link, "paused+on+purpose") {
		t.Fatalf("link %q", link)
	}
	list, err := b.srv.Store().Annotations(ctx, "atelier", 0, 0)
	if err != nil || len(list) != 1 {
		t.Fatalf("a plan wrote: %v %v", list, err)
	}
	for _, bad := range []string{
		`{"cluster":"atelier","nature":"idea","scope":"cluster","from":"-1h","text":"x"}`,
		`{"cluster":"atelier","nature":"note","scope":"cluster","name":"a","from":"-1h","text":"x"}`,
		`{"cluster":"atelier","nature":"note","scope":"topic","from":"-1h","text":"x"}`,
		`{"cluster":"atelier","nature":"note","scope":"cluster","text":"x"}`,
		`{"cluster":"atelier","nature":"note","scope":"cluster","from":"-1h","text":""}`,
		`{"cluster":"atelier","nature":"note","scope":"cluster","from":"-1h","text":"` + strings.Repeat("a", 501) + `"}`,
		`{"cluster":"nope","nature":"note","scope":"cluster","from":"-1h","text":"x"}`,
	} {
		if _, err := b.cat.Run(ctx, b.env(operator), "plan_annotation", json.RawMessage(bad)); err == nil {
			t.Errorf("accepted: %s", bad)
		}
	}
}

// plan_alerts_seen and plan_silence_cluster prepare the two gestures of the alerts screen and write nothing.
func TestAlertGesturePlans(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	out := b.run("plan_alerts_seen", `{"cluster":"atelier"}`)
	if link, _ := out["link"].(string); !strings.Contains(link, "/c/atelier/alerts") || !strings.Contains(link, "status=not_seen") {
		t.Fatalf("seen: %v", out)
	}
	out = b.run("plan_silence_cluster", `{"cluster":"atelier","minutes":240,"reason":"upgrade"}`)
	link, _ := out["link"].(string)
	if !strings.Contains(link, "/c/atelier/alerts") || !strings.Contains(link, "silence=cluster") || !strings.Contains(link, "minutes=240") || !strings.Contains(link, "reason=upgrade") {
		t.Fatalf("silence: %q", link)
	}
	if got, err := b.srv.Store().Silences(context.Background(), "atelier", b.clk.Now().UnixMilli()); err != nil || len(got) != 0 {
		t.Fatalf("a plan wrote: %v %v", got, err)
	}
	for _, bad := range []string{`{"cluster":"atelier","minutes":0}`, `{"cluster":"atelier","minutes":90}`, `{"cluster":"atelier","minutes":99999}`, `{"cluster":"nope"}`} {
		if _, err := b.cat.Run(context.Background(), b.env(operator), "plan_silence_cluster", json.RawMessage(bad)); err == nil {
			t.Errorf("accepted: %s", bad)
		}
	}
}
