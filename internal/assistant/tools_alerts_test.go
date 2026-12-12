package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/auth"
)

// alertsAPI answers the alerts routes of two clusters, as the API does for a person who sees only "prod".
type alertsAPI struct{ calls []string }

func (s *alertsAPI) Call(_ context.Context, _ auth.User, method, target string, _ any) (int, []byte, error) {
	s.calls = append(s.calls, method+" "+target)
	var v any
	switch {
	case strings.HasPrefix(target, "/api/v1/alerts?") || target == "/api/v1/alerts":
		if strings.Contains(target, "cluster=hidden") {
			return 404, []byte(`{"error":"unknown cluster","code":"not_found"}`), nil
		}
		v = map[string]any{"items": []map[string]any{
			{"cluster": "prod", "id": "machine_lost:kafka-b", "kind": "machine_lost", "severity": "severe", "subject": "kafka-b", "items": []string{"kafka-b"}, "total": 1,
				"episode": map[string]any{"id": 12, "ref": "a-12", "cluster": "prod", "alert": "machine_lost:kafka-b", "kind": "machine_lost", "severity": "severe", "subject": "kafka-b",
					"opened": 1_790_000_000_000, "status": "taken", "taken": map[string]any{"by": "ann", "at": 1_790_000_100_000, "note": "on it"},
					"seen":       []map[string]any{{"user": "bob", "at": 1_790_000_050_000}},
					"deliveries": []map[string]any{{"channel": "webhook", "first": 1_790_000_020_000, "reminders": 2, "error": ""}}}},
			{"cluster": "prod", "id": "young", "kind": "under_min_isr", "severity": "warn", "total": 1}, // no episode: not an alert yet
		}}
	case strings.HasPrefix(target, "/api/v1/alerts/history"):
		v = map[string]any{"episodes": []map[string]any{
			{"id": 13, "ref": "a-13", "cluster": "prod", "alert": "x", "kind": "under_min_isr", "severity": "warn", "opened": 1_790_000_000_000, "closed": 1_790_000_600_000,
				"status": "closed", "resolved_alone": true, "seen": []any{}, "deliveries": []any{}},
			{"id": 14, "ref": "a-14", "cluster": "prod", "alert": "y", "kind": "machine_lost", "severity": "severe", "opened": 1_790_000_000_000, "status": "not_seen", "seen": []any{}, "deliveries": []any{}},
			{"id": 15, "ref": "a-15", "cluster": "prod", "alert": "z", "kind": "rule_crossed", "severity": "warn", "opened": 1_790_000_000_000, "closed": 1_790_000_300_000,
				"closed_by": "rule_cut", "status": "closed", "resolved_alone": false, "seen": []any{}, "deliveries": []any{}},
		}}
	case strings.HasPrefix(target, "/api/v1/alerts/episodes/13"):
		v = map[string]any{"id": 13, "items": []string{"orders"}, "total": 1}
	default:
		return 404, []byte(`{}`), nil
	}
	b, _ := json.Marshal(v)
	return 200, b, nil
}

func TestAlertsToolOpenAndClosed(t *testing.T) {
	api := &alertsAPI{}
	cat := New(api)
	run := func(args string) map[string]any {
		t.Helper()
		out, err := cat.Run(context.Background(), Env{User: operator, Base: "https://k.local"}, "alerts", json.RawMessage(args))
		if err != nil {
			t.Fatal(err)
		}
		var ans map[string]any
		if err := json.Unmarshal(out, &ans); err != nil {
			t.Fatal(err)
		}
		return ans
	}
	ans := run(`{}`)
	items := ans["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("open: %v", ans)
	}
	a := items[0].(map[string]any)
	if a["id"] != "a-12" || a["status"] != "taken" || a["link"] != "https://k.local/c/prod/alerts?a=12" {
		t.Errorf("%v", a)
	}
	if tk := a["taken"].(map[string]any); tk["by"] != "ann" || tk["note"] != "on it" {
		t.Errorf("taken: %v", tk)
	}
	if ch := a["channels"].([]any)[0].(map[string]any); ch["reminders"] != float64(2) {
		t.Errorf("channels: %v", ch)
	}
	if objs := a["objects"].([]any); len(objs) != 1 || !strings.HasPrefix(objs[0].(map[string]any)["link"].(string), "https://k.local/c/prod/") {
		t.Errorf("objects: %v", objs)
	}

	closed := run(`{"state":"closed","since":"-24h"}`)
	got := closed["items"].([]any)
	if len(got) != 2 || got[0].(map[string]any)["resolved_alone"] != true || got[0].(map[string]any)["objects_total"] != float64(1) {
		t.Errorf("closed: %v", closed)
	}
	// An episode closed because its rule was cut says so, and is not resolved by itself.
	if cut := got[1].(map[string]any); cut["closed_by"] != "rule_cut" || cut["resolved_alone"] == true {
		t.Errorf("rule cut: %v", cut)
	}
	if all := run(`{"state":"all"}`); len(all["items"].([]any)) != 3 {
		t.Errorf("all: %v", all)
	}
	// Reading notes no view: nothing but GET went to the API.
	for _, c := range api.calls {
		if !strings.HasPrefix(c, "GET ") {
			t.Errorf("a call that is not a read: %s", c)
		}
	}
}

// A cluster the person has no role on is not found: the API says so and the tool passes it on.
func TestAlertsToolHidesAClusterWithoutRole(t *testing.T) {
	cat := New(&alertsAPI{})
	if _, err := cat.Run(context.Background(), Env{User: operator}, "alerts", json.RawMessage(`{"cluster":"hidden"}`)); err == nil || !strings.Contains(err.Error(), "unknown cluster") {
		t.Errorf("err = %v", err)
	}
	if _, err := cat.Run(context.Background(), Env{User: operator}, "alerts", json.RawMessage(`{"state":"nope"}`)); err == nil {
		t.Error("a wrong state is accepted")
	}
}
