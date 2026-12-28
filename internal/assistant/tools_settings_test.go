package assistant

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestTheRulesToolSaysTheThresholds(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	out := b.run("rules", `{"limits":true}`)
	got := out["limits"].([]any)
	if len(got) != 8 || got[0].(map[string]any)["key"] != "disk_full" || out["link"] != "/settings?section=alerts" {
		t.Errorf("%+v", out)
	}
}

func TestTheTeamsToolSaysEveryCluster(t *testing.T) {
	b := newBench(t, governanceYAML)
	b.collect(4)
	out := b.run("teams", `{"everywhere":true}`)
	if len(out["teams"].([]any)) != 2 || out["none"] == nil || out["link"] != "/settings?section=teams" {
		t.Errorf("%+v", out)
	}
}

// At 40 clusters both answers stay within their bound, and say what they left out.
func TestTheAnswersOnEveryClusterStayBounded(t *testing.T) {
	limits, reach := map[string]any{}, map[string]any{}
	var clusters []any
	for i := range 80 {
		clusters = append(clusters, map[string]any{"id": fmt.Sprintf("kafka-production-%02d", i), "state": []string{"calm", "past"}[min(i%40, 1)], "topics": 100, "groups": 100})
	}
	var lines, teams []any
	for i := range 8 {
		lines = append(lines, map[string]any{"key": fmt.Sprint(i), "clusters": clusters})
		teams = append(teams, map[string]any{"name": fmt.Sprint(i), "clusters": clusters})
	}
	limits["limits"], reach["teams"], reach["none"] = lines, teams, map[string]any{"clusters": clusters}
	boundLimits(limits)
	boundReach(reach)
	for _, out := range []map[string]any{limits, reach} {
		b, _ := json.Marshal(out)
		if len(b) > MaxResult || !strings.Contains(string(b), "left_out") {
			t.Errorf("%d bytes: %.200s", len(b), b)
		}
	}
}
