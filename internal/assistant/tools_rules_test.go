package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/auth"
)

// rulesAPI answers the view of the rules and the replay of a draft, and keeps what it was asked.
type rulesAPI struct{ calls []string }

func (s *rulesAPI) Call(_ context.Context, _ auth.User, method, target string, body any) (int, []byte, error) {
	s.calls = append(s.calls, method+" "+target)
	if method == "POST" {
		b, _ := json.Marshal(body)
		s.calls = append(s.calls, string(b))
		out, _ := json.Marshal(map[string]any{"state": "ok", "count": 3, "total_ms": 1800000, "from": 1_790_000_000_000, "to": 1_790_900_000_000,
			"episodes": []map[string]any{{"start": 1_790_100_000_000, "end": 1_790_100_600_000, "duration_ms": 600000, "objects": 2, "top": "web.pages", "worst": 132.5}}})
		return 200, out, nil
	}
	b, _ := json.Marshal(map[string]any{
		"environment": "production",
		"items": []map[string]any{{"name": "late", "kind": "threshold", "metric": "group.lag_seconds", "op": ">", "value": 600, "unit": "seconds", "for": 600000, "severity": "severe",
			"match": "^click", "state_now": map[string]any{"state": "crossed", "objects": 1}, "replay": map[string]any{"state": "pending"}}},
		"shipped": []map[string]any{
			{"kind": "retention_risk", "family": "consumers", "cuttable": true, "off_in": []string{"development"}, "active": true, "state": "calm", "days": []int{0, 2, 1}},
			{"kind": "storage_failed", "family": "koncierge", "cuttable": false, "off_in": []string{}, "active": true, "state": "calm", "days": []int{}},
		},
		"coverage": map[string]any{"group": "clickstream", "rules": []map[string]any{{"name": "late", "crossed": true}},
			"shipped":  []map[string]any{{"kind": "group_emptied", "active": false, "crossed": false}},
			"silences": []map[string]any{{"until": 1_790_000_900_000, "scope": "kind", "object": "stopped_with_lag"}}},
	})
	return 200, b, nil
}

func TestRulesToolReadsWhatWatchesAClusterAndAGroup(t *testing.T) {
	api := &rulesAPI{}
	out, err := New(api).Run(context.Background(), Env{User: operator, Base: "https://k.local"}, "rules", json.RawMessage(`{"cluster":"prod"}`))
	if err != nil {
		t.Fatal(err)
	}
	var ans struct {
		Environment string
		Rules       []map[string]any
		Shipped     []map[string]any
	}
	if err := json.Unmarshal(out, &ans); err != nil || ans.Environment != "production" || len(ans.Rules) != 1 || len(ans.Shipped) != 2 {
		t.Fatalf("%v %s", err, out)
	}
	if ans.Rules[0]["state"] != "crossed" || ans.Rules[0]["for"] != "10m0s" || ans.Shipped[0]["opened_in_15_days"] != float64(3) || ans.Shipped[1]["cannot_be_cut"] != true {
		t.Errorf("%s", out)
	}
	out, err = New(api).Run(context.Background(), Env{User: operator, Base: "https://k.local"}, "rules", json.RawMessage(`{"cluster":"prod","group":"clickstream"}`))
	if err != nil || !strings.Contains(string(out), "rules_that_follow_it") || !strings.Contains(string(out), "stopped_with_lag") || strings.Contains(string(out), `"shipped":`) {
		t.Errorf("%v %s", err, out)
	}
	for _, c := range api.calls {
		if !strings.HasPrefix(c, "GET ") {
			t.Errorf("not a read: %s", c)
		}
	}
}

func TestRuleTrialToolAsksTheCountAndWritesNothing(t *testing.T) {
	api := &rulesAPI{}
	out, err := New(api).Run(context.Background(), Env{User: operator, Base: "https://k.local"}, "rule_trial", json.RawMessage(`{"cluster":"prod","metric":"topic.produced","op":">","value":118,"for":"5m","match":"^web"}`))
	if err != nil {
		t.Fatal(err)
	}
	var ans map[string]any
	if err := json.Unmarshal(out, &ans); err != nil || ans["state"] != "ok" || ans["would_have_sounded"] != float64(3) {
		t.Fatalf("%v %s", err, out)
	}
	if len(api.calls) != 2 || api.calls[0] != "POST /api/v1/clusters/prod/rules/replay" || !strings.Contains(api.calls[1], `"metric":"topic.produced"`) || !strings.Contains(api.calls[1], `"for":"5m"`) {
		t.Errorf("calls: %v", api.calls)
	}
}

// thresholdsAPI answers a view of the rules that has a shipped threshold, a rule against the rack and a rule on events with an except.
type thresholdsAPI struct{ calls []string }

func (s *thresholdsAPI) Call(_ context.Context, _ auth.User, method, target string, body any) (int, []byte, error) {
	s.calls = append(s.calls, method+" "+target)
	if method == "POST" {
		b, _ := json.Marshal(body)
		s.calls = append(s.calls, string(b))
		out, _ := json.Marshal(map[string]any{"state": "ok", "count": 2, "from": 1_790_000_000_000, "to": 1_790_900_000_000,
			"episodes": []map[string]any{{"start": 1_790_100_000_000, "end": 1_790_100_060_000, "duration_ms": 60000, "objects": 3, "top": "prod.a"}}})
		return 200, out, nil
	}
	b, _ := json.Marshal(map[string]any{
		"environment": "production",
		"items": []map[string]any{
			{"name": "p99-rack", "kind": "threshold", "metric": "broker.produce_p99_ms", "op": ">", "value": 80, "unit": "ms", "for": 900000, "severity": "warn", "vs": "peers", "floor": 20,
				"state_now": map[string]any{"state": "calm", "objects": 0}},
			{"name": "topics-prod", "kind": "event", "types": []string{"topic_deleted"}, "match": "^prod\\.", "except": "^prod\\.tmp-", "off_in": []string{"development"}, "severity": "severe"},
		},
		"shipped": []map[string]any{
			{"kind": "threshold", "name": "produce_failures", "family": "brokers", "metric": "broker.produce_failed_ratio", "op": ">", "unit": "ratio", "value": 0.2, "for": 300000,
				"default_value": 0.1, "default_for": 300000, "active": true, "state": "crossed", "objects": 2, "off_in": []string{"development"}, "measured": 9, "brokers": 12},
		},
	})
	return 200, b, nil
}

func TestRulesToolSaysTheShippedThresholdsThePeersAndTheEventFields(t *testing.T) {
	api := &thresholdsAPI{}
	out, err := New(api).Run(context.Background(), Env{User: operator, Base: "https://k.local"}, "rules", json.RawMessage(`{"cluster":"prod"}`))
	if err != nil {
		t.Fatal(err)
	}
	var ans struct {
		Rules      []map[string]any
		Shipped    []map[string]any
		Thresholds []map[string]any `json:"shipped_thresholds"`
	}
	if err := json.Unmarshal(out, &ans); err != nil || len(ans.Shipped) != 0 || len(ans.Thresholds) != 1 || len(ans.Rules) != 2 {
		t.Fatalf("%v %s", err, out)
	}
	th := ans.Thresholds[0]
	if th["name"] != "produce_failures" || th["measured_on_brokers"] != "9 of 12" || th["state"] != "crossed" || th["default"] != "> 10% for 5 min" || th["condition"] != "broker.produce_failed_ratio > 20% for 5 min" {
		t.Errorf("%v", th)
	}
	if c, _ := ans.Rules[0]["condition"].(string); !strings.Contains(c, "vs the other brokers of the rack") || strings.Contains(c, "yesterday") {
		t.Errorf("peers: %v", ans.Rules[0])
	}
	if ans.Rules[1]["except"] != "^prod\\.tmp-" || ans.Rules[1]["cut_in"] == nil {
		t.Errorf("events: %v", ans.Rules[1])
	}
}

func TestRuleTrialToolAcceptsPeersAndARuleOnEvents(t *testing.T) {
	api := &thresholdsAPI{}
	env := Env{User: operator, Base: "https://k.local"}
	if _, err := New(api).Run(context.Background(), env, "rule_trial", json.RawMessage(`{"cluster":"prod","metric":"broker.produce_p99_ms","op":">","value":80,"vs":"peers","floor":20}`)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(api.calls[1], `"vs":"peers"`) {
		t.Errorf("%v", api.calls)
	}
	api.calls = nil
	out, err := New(api).Run(context.Background(), env, "rule_trial", json.RawMessage(`{"cluster":"prod","types":["topic_deleted"],"match":"^prod\\.","except":"^prod\\.tmp-","off_in":["development"]}`))
	if err != nil || !strings.Contains(string(out), "would_have_sounded") || !strings.Contains(api.calls[1], `"types":["topic_deleted"]`) || !strings.Contains(api.calls[1], `"off_in":["development"]`) {
		t.Errorf("%v %s %v", err, out, api.calls)
	}
	if _, err := New(api).Run(context.Background(), env, "rule_trial", json.RawMessage(`{"cluster":"prod","metric":"topic.produced"}`)); err == nil {
		t.Error("a threshold without op and value")
	}
}
