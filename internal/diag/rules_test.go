package diag

import (
	"encoding/json"
	"strings"
	"testing"
)

// A relative rule says its reference and its floor; an absolute one does not, so that what the
// API gives for it does not change.
func TestRuleInfoCarriesTheReferenceOfARelativeRule(t *testing.T) {
	abs, _ := json.Marshal(RuleInfo{Metric: "topic.bytes", Op: ">", Value: 1, Unit: "bytes", For: 1000})
	if strings.Contains(string(abs), "vs") || strings.Contains(string(abs), "floor") {
		t.Errorf("%s", abs)
	}
	rel, _ := json.Marshal(RuleInfo{Metric: "topic.produced", Op: "<", Value: -50, Unit: "messages/s", For: 600000, Vs: "1d", Floor: 10})
	if !strings.Contains(string(rel), `"vs":"1d"`) || !strings.Contains(string(rel), `"floor":10`) {
		t.Errorf("%s", rel)
	}
}
