package assistant

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// A give on many clusters stays within the bound: the names and the rows go, the takes last, the totals stay.
func TestTeamsGiveStaysWithinTheBound(t *testing.T) {
	long := strings.Repeat("n", 40)
	var rows []any
	for i := range 60 {
		rows = append(rows, map[string]any{"cluster": fmt.Sprintf("cluster-%02d", i), "n": float64(i + 1), "team": "payments", "names": []any{long, long, long, long, long}})
	}
	rule := func() map[string]any {
		return map[string]any{"pattern": "^a", "gains": append([]any{}, rows...), "takes": append([]any{}, rows[:30]...)}
	}
	out := map[string]any{"rules": []any{rule(), rule()}}
	boundGive(out)
	b, _ := json.Marshal(out)
	r := out["rules"].([]any)[0].(map[string]any)
	total, _ := r["gains_total"].(map[string]any)
	if len(b) > MaxResult || total == nil || total["rows"] != 60 || total["objects"] != 1830 || len(r["takes"].([]any)) != 30 || out["cut"] == nil {
		t.Errorf("%d bytes, total %v, takes %d", len(b), total, len(r["takes"].([]any)))
	}
}

// The objects are cut before the teams.
func TestTeamsObjectsAreCutBeforeTheTeams(t *testing.T) {
	items := make([]string, 100)
	for i := range items {
		items[i] = strings.Repeat("o", 250)
	}
	objects := map[string]any{"items": items, "shown": len(items)}
	ans := map[string]any{"teams": []string{strings.Repeat("t", 4000)}, "objects": objects}
	cutObjects(ans, objects, items)
	b, _ := json.Marshal(ans)
	if n := len(objects["items"].([]string)); len(b) > MaxResult || n == 0 || n == 100 || objects["shown"] != n || objects["cut"] == nil {
		t.Errorf("%d bytes, %d objects, %v", len(b), n, objects["shown"])
	}
}
