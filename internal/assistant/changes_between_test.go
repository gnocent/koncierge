package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/config"
)

// The tool changes_between says what the screen Before and after says, over a period of the history.
func TestChangesBetween(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(4)
	out := b.run("changes_between", `{"cluster":"atelier","from":"-45s","open":true}`)
	link, _ := out["link"].(string)
	if !strings.Contains(link, "/c/atelier/compare?from=") || out["opened_link"] != link {
		t.Errorf("link: %v", out)
	}
	for _, k := range []string{"partitions_changed", "leaders_changed", "topics", "consumer_groups_created", "brokers"} {
		if _, ok := out[k]; !ok {
			t.Errorf("no %s: %v", k, out)
		}
	}
	if raw, _ := json.Marshal(out); len(raw) > MaxResult {
		t.Errorf("%d bytes", len(raw))
	}
	for _, args := range []string{`{"cluster":"atelier","from":"-15s","to":"-30s"}`, `{"cluster":"atelier","to":"2000-01-01T00:00:00Z"}`} {
		if _, err := b.cat.Run(context.Background(), b.env(operator), "changes_between", json.RawMessage(args)); err == nil {
			t.Errorf("%s: accepted", args)
		}
	}
}
