package diag

import (
	"encoding/json"
	"strings"
	"testing"
)

// A rule says its added conditions; one without any does not say "and".
func TestRuleInfoSaysTheAddedConditions(t *testing.T) {
	plain, _ := json.Marshal(RuleInfo{Metric: "host.cpu_busy", Op: ">", Value: 0.9, Unit: "ratio"})
	if strings.Contains(string(plain), "and") {
		t.Errorf("%s", plain)
	}
	with, _ := json.Marshal(RuleInfo{Metric: "host.cpu_busy", Op: ">", Value: 0.9, Unit: "ratio", And: []RuleAnd{{Metric: "host.memory_used_ratio", Op: ">=", Value: 0.85, Unit: "ratio"}}})
	if !strings.Contains(string(with), `"and":[{"metric":"host.memory_used_ratio","op":"\u003e=","value":0.85,"unit":"ratio"}]`) {
		t.Errorf("%s", with)
	}
}
