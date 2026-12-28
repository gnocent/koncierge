package assistant

import (
	"context"
	"encoding/json"
	"fmt"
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

// coverAPI answers a view of the rules before the first pass of the alerts, with a shipped problem left out everywhere.
type coverAPI struct{}

func (coverAPI) Call(context.Context, auth.User, string, string, any) (int, []byte, error) {
	b, _ := json.Marshal(map[string]any{
		"environment": "production",
		"shipped": []map[string]any{
			{"kind": "growing_lag", "family": "consumers", "cuttable": true, "active": false, "excluded": true, "state": "unknown", "days": []int{}},
		},
		"coverage": map[string]any{"group": "clickstream", "shipped": []map[string]any{
			{"kind": "growing_lag", "active": false, "excluded": true, "crossed": false, "state": "unknown"},
			{"kind": "group_emptied", "active": false, "excluded": false, "crossed": false, "state": "unknown"},
		}},
	})
	return 200, b, nil
}

func TestRulesToolSaysExcludedAndNotEvaluated(t *testing.T) {
	env := Env{User: operator, Base: "https://k.local"}
	var ans struct {
		Shipped []map[string]any
		About   []map[string]any `json:"shipped_about_groups"`
	}
	out, err := New(coverAPI{}).Run(context.Background(), env, "rules", json.RawMessage(`{"cluster":"prod","group":"clickstream"}`))
	if err != nil || json.Unmarshal(out, &ans) != nil || len(ans.About) != 2 {
		t.Fatalf("%v %s", err, out)
	}
	if ans.About[0]["excluded"] != true || ans.About[1]["excluded"] != false || ans.About[0]["state"] != "unknown" || ans.About[1]["followed_here"] != false {
		t.Errorf("group: %s", out)
	}
	out, err = New(coverAPI{}).Run(context.Background(), env, "rules", json.RawMessage(`{"cluster":"prod"}`))
	if err != nil || json.Unmarshal(out, &ans) != nil || len(ans.Shipped) != 1 {
		t.Fatalf("%v %s", err, out)
	}
	if ans.Shipped[0]["excluded"] != true || ans.Shipped[0]["state"] != "unknown" {
		t.Errorf("general: %s", out)
	}
}

// ringingAPI answers a coverage where one shipped problem names the group and has an open alert, and one does not.
type ringingAPI struct{}

func (ringingAPI) Call(context.Context, auth.User, string, string, any) (int, []byte, error) {
	b, _ := json.Marshal(map[string]any{"coverage": map[string]any{"group": "clickstream", "shipped": []map[string]any{
		{"kind": "growing_lag", "active": true, "crossed": true, "state": "crossed", "since": 1_790_000_000_000, "episode": 12},
		{"kind": "group_stuck", "active": true, "crossed": false, "state": "calm"},
	}}})
	return 200, b, nil
}

func TestRulesToolSaysSinceWhenAShippedProblemRingsForTheGroup(t *testing.T) {
	out, err := New(ringingAPI{}).Run(context.Background(), Env{User: operator, Base: "https://k.local"}, "rules", json.RawMessage(`{"cluster":"prod","group":"clickstream"}`))
	if err != nil {
		t.Fatal(err)
	}
	var ans struct {
		About []map[string]any `json:"shipped_about_groups"`
	}
	if err := json.Unmarshal(out, &ans); err != nil || len(ans.About) != 2 {
		t.Fatalf("%v %s", err, out)
	}
	if ans.About[0]["since"] != "2026-09-21T14:13:20Z" || ans.About[0]["episode"] != "a-12" {
		t.Errorf("rings: %v", ans.About[0])
	}
	_, since := ans.About[1]["since"]
	_, episode := ans.About[1]["episode"]
	if since || episode {
		t.Errorf("calm: %v", ans.About[1])
	}
}

// manyRulesAPI answers the view of the rules of a crowded cluster: 40 rules and 63 problems, each with its details.
type manyRulesAPI struct{}

func (manyRulesAPI) Call(context.Context, auth.User, string, string, any) (int, []byte, error) {
	name := strings.Repeat("consumer-group-of-a-long-name-", 2)
	objects := []map[string]any{{"name": name, "value": 1.0, "near": 0.5}, {"name": name, "value": 2.0}, {"name": name, "value": 3.0}}
	var items, shipped []map[string]any
	for i := range 40 {
		items = append(items, map[string]any{"name": fmt.Sprintf("rule-%d", i), "kind": "threshold", "metric": "group.lag", "op": ">", "value": 1, "severity": "warn", "active": true,
			"tells": []string{"webhook", "mail"}, "state_now": map[string]any{"state": "calm", "at": 1_790_000_000_000, "measured": 3, "calm": objects}})
	}
	for i := range 63 {
		state := "calm"
		if i == 62 {
			state = "crossed"
		}
		shipped = append(shipped, map[string]any{"kind": fmt.Sprintf("kind_%d", i), "family": "consumers", "active": true, "state": state, "tells": []string{"webhook"},
			"items": []map[string]any{{"name": name}}, "episodes": []map[string]any{{"start": 1_790_000_000_000}}, "days": []int{1}})
	}
	b, _ := json.Marshal(map[string]any{"environment": "production", "items": items, "shipped": shipped,
		"channels": []map[string]any{{"channel": "webhook", "min_severity": "info", "failing": true}}, "min_duration_ms": 600000})
	return 200, b, nil
}

func TestRulesToolKeepsACrowdedClusterWithinItsBound(t *testing.T) {
	out, err := New(manyRulesAPI{}).Run(context.Background(), Env{User: operator, Base: "https://k.local"}, "rules", json.RawMessage(`{"cluster":"prod"}`))
	if err != nil {
		t.Fatal(err)
	}
	var ans struct {
		Channels []map[string]any
		Shipped  []map[string]any
		LeftOut  string `json:"details_left_out"`
	}
	if err := json.Unmarshal(out, &ans); err != nil || len(out) > MaxResult || ans.LeftOut == "" || len(ans.Channels) != 1 {
		t.Fatalf("%v %d %s", err, len(out), ans.LeftOut)
	}
	for _, s := range ans.Shipped {
		if s["kind"] == "kind_62" && s["items"] != nil && s["tells"] != nil && s["open_in_7_days"] == float64(1) {
			return
		}
	}
	t.Errorf("the crossed problem lost its details: %s", out)
}
