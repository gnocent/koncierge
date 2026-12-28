package assistant

import "testing"

// The last age of a group is dated: it may be older than the last slot.
func TestFlowToolDatesTheLastAgeOfAGroup(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	b.collect(140)
	g := b.run("flow", `{"group":"clickstream-agg"}`)["groups"].([]any)[0].(map[string]any)
	if behind, _ := g["behind"].(map[string]any); behind == nil || behind["last_at"] == nil {
		t.Errorf("behind: %v", g["behind"])
	}
}
