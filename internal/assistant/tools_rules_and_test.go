package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/auth"
)

// andAPI answers a view with a rule that has an added condition, a replay that compares with the main condition alone, and one
// that names the metric without series.
type andAPI struct{ calls []string }

func (s *andAPI) Call(_ context.Context, _ auth.User, method, target string, body any) (int, []byte, error) {
	s.calls = append(s.calls, method+" "+target)
	if method == "POST" {
		b, _ := json.Marshal(body)
		s.calls = append(s.calls, string(b))
		if strings.Contains(string(b), "restarts") {
			out, _ := json.Marshal(map[string]any{"state": "unreplayable", "reason": "journal", "metric": "broker.restarts_24h"})
			return 200, out, nil
		}
		out, _ := json.Marshal(map[string]any{"state": "ok", "count": 1, "from": 1_790_000_000_000, "to": 1_790_900_000_000, "alone": map[string]any{"count": 9, "total_ms": 5400000},
			"episodes": []map[string]any{{"start": 1_790_100_000_000, "end": 1_790_100_600_000, "duration_ms": 600000, "objects": 1, "top": "4"}}})
		return 200, out, nil
	}
	b, _ := json.Marshal(map[string]any{"environment": "production", "items": []map[string]any{{"name": "cpu-busy", "kind": "threshold", "metric": "broker.process_cpu", "op": ">", "value": 0.9, "unit": "ratio",
		"for": 600000, "severity": "warn", "and": []map[string]any{{"metric": "broker.network_idle", "op": "<", "value": 0.2, "unit": "ratio"}}}}})
	return 200, b, nil
}

func TestRulesToolsSayTheAddedConditions(t *testing.T) {
	api := &andAPI{}
	run := func(tool, in string) string {
		out, err := New(api).Run(context.Background(), Env{User: operator, Base: "https://k.local"}, tool, json.RawMessage(in))
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	if got := run("rules", `{"cluster":"prod"}`); !strings.Contains(got, `and broker.network_idle \u003c 20%`) {
		t.Errorf("rules: %s", got)
	}
	got := run("rule_trial", `{"cluster":"prod","metric":"broker.process_cpu","op":">","value":0.9,"and":[{"metric":"broker.network_idle","op":"<","value":0.2}]}`)
	if !strings.Contains(got, `"main_condition_alone_would_have_sounded":9`) || !strings.Contains(api.calls[len(api.calls)-1], `"and":[{"metric":"broker.network_idle"`) {
		t.Errorf("trial: %s / %v", got, api.calls)
	}
	if got := run("rule_trial", `{"cluster":"prod","metric":"broker.process_cpu","op":">","value":0.9,"and":[{"metric":"broker.restarts_24h","op":">","value":1}]}`); !strings.Contains(got, `"metric_without_series":"broker.restarts_24h"`) {
		t.Errorf("unreplayable: %s", got)
	}
}
