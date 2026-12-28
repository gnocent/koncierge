package assistant

import (
	"strings"
	"testing"
)

// The remedy of a group that reads slower than what is written follows the advice of the page of its topic.
func TestSlowGroupMembersAreAddedOnlyAsTheScreensSay(t *testing.T) {
	for _, c := range []struct {
		name    string
		members int
		advice  map[string]any
		want    string
		adds    bool
	}{
		{"all late", 2, map[string]any{"code": "add_members", "group": "g", "members": 2, "need": 4}, "4 instead of 2", true},
		{"one member behind", 1, map[string]any{"code": "look_machine", "group": "g", "host": "10.0.0.8", "share": 0.5}, "Look at machine 10.0.0.8: it reads 50 %", false},
		{"stopped", 0, map[string]any{"code": "restart_reader", "group": "g"}, "", false},
		{"members unknown", 3, map[string]any{"code": "look_members", "group": "g"}, "look at the members", false},
		{"a member per partition", 3, map[string]any{"code": "add_members", "group": "g", "members": 3, "need": 3, "capped": true}, "already has a member per partition", false},
		{"range, the widest topic", 10, map[string]any{"code": "add_members", "group": "g", "members": 10, "need": 4, "capped": true, "by": "widest_topic", "cap": 4}, "as many members as its widest topic has partitions (4)", false},
	} {
		reading := map[string]any{"topic": "t", "lag": 4000}
		if c.members > 0 {
			reading["catchup"] = map[string]any{"state": "never", "topic": "t", "read": 800.0, "produced": 900.0}
		}
		summary := map[string]any{"state": "Stable", "members": c.members, "lag": 5000,
			"verdict": map[string]any{"proofs": []any{map[string]any{"code": "lag_growing", "text": "The lag grows.", "values": map[string]any{"topic": "t"}}}}}
		// Once with the figures of the reading, once with the proof of the verdict alone.
		for _, readings := range [][]any{{reading}, {map[string]any{"topic": "t", "lag": 4000}}} {
			m := runFake(t, map[string]any{
				"/clusters/c/groups/g": map[string]any{"at": t0.UnixMilli(), "summary": summary, "readings": readings},
				"/clusters/c/topics/t": map[string]any{"summary": map[string]any{"partitions": 3}, "advice": []any{c.advice}},
				"/clusters/c/issues":   map[string]any{"items": []any{}},
			}, "diagnose_group", `{"cluster":"c","group":"g"}`)
			var remedy string
			for _, f := range m["causes"].([]any) {
				if f := f.(map[string]any); f["cause"] == "slower_than_producers" {
					remedy = f["remedy"].(string)
				}
			}
			if remedy == "" || !strings.Contains(remedy, c.want) || strings.Contains(remedy, "add consumers") != c.adds {
				t.Errorf("%s: %q", c.name, remedy)
			}
		}
	}
}
