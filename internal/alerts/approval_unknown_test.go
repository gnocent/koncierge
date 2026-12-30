package alerts

import (
	"encoding/json"
	"strings"
	"testing"
)

// An approved request whose action Kafka did not answer is not said to have failed: it may have run.
func TestApprovalWithAnUnknownOutcomeSaysKafkaDidNotAnswer(t *testing.T) {
	a := ApprovalInfo{ID: 7, State: ApprovalFailed, Kind: "topic.delete", Target: "orders", Author: "ann", DecidedBy: "bob"}
	if got := a.line(); got != "Approved by bob, and it failed: topic.delete orders (requested by ann)" {
		t.Errorf("failed: %q", got)
	}
	a.Unknown = true
	if got := a.line(); got != "Approved by bob, and Kafka did not answer: it may have run, check the cluster: topic.delete orders (requested by ann)" {
		t.Errorf("unknown: %q", got)
	}
	raw, _ := json.Marshal(a)
	if !strings.Contains(string(raw), `"unknown":true`) {
		t.Errorf("json: %s", raw)
	}
	a.Unknown = false
	if raw, _ = json.Marshal(a); strings.Contains(string(raw), "unknown") {
		t.Errorf("absent when known: %s", raw)
	}
}
