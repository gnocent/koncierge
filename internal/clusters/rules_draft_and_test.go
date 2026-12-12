package clusters

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func (r *rig) draftFull(body map[string]any) replayOut {
	r.t.Helper()
	for i := 0; i < 3000; i++ {
		status, b := r.post("/api/v1/clusters/demo/rules/replay", body)
		if status != 200 {
			r.t.Fatalf("draft: %d %s", status, b)
		}
		if !strings.Contains(string(b), `"pending"`) {
			var out replayOut
			if err := json.Unmarshal(b, &out); err != nil {
				r.t.Fatal(err)
			}
			return out
		}
		time.Sleep(20 * time.Millisecond)
	}
	r.t.Fatal("still pending")
	return replayOut{}
}

// A draft with added conditions is replayed on all of them, and says what its first condition alone would have done:
// the rule that no object meets has no episode where the first alone had one; a rule that adds nothing agrees with it.
func TestDraftWithAndSaysWhatTheFirstConditionAloneWouldHaveDone(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	for range 130 {
		r.runAgents(1)
		if _, _, err := r.c.liveIssues(r.ctx); err != nil {
			t.Fatal(err)
		}
	}
	r.c.coll.Flush(r.ctx)
	plain := r.draftFull(draft(nil))
	if plain.Alone != nil || plain.Count < 1 {
		t.Fatalf("without and: %+v", plain)
	}
	never := r.draftFull(draft(map[string]any{"and": []map[string]any{{"metric": "broker.process_cpu", "op": "<", "value": 0.2}}}))
	if never.State != replayOK || never.Count != 0 || never.Alone == nil || never.Alone.Count != plain.Count {
		t.Errorf("never: %+v alone %+v", never, never.Alone)
	}
	same := r.draftFull(draft(map[string]any{"and": []map[string]any{{"metric": "broker.network_idle", "op": ">", "value": -1}}}))
	if same.Count != plain.Count || same.Alone == nil || same.Alone.Count != plain.Count || same.Alone.TotalMs != plain.TotalMs {
		t.Errorf("same: %+v alone %+v", same, same.Alone)
	}
	status, b := r.post("/api/v1/clusters/demo/rules/replay", draft(map[string]any{"and": []map[string]any{{"metric": "broker.nope", "op": ">", "value": 1}}}))
	if status != 400 || !strings.Contains(string(b), `"field":"and`) {
		t.Errorf("bad condition: %d %s", status, b)
	}
}
