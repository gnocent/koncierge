package assistant

import (
	"context"
	"encoding/json"
	"testing"

	"koncierge/internal/config"
)

// Finding 20: a plan that is not the one asked is not prepared: a broker that is not a whole number is refused, never dropped
// or cut.
func TestPlanDemoteRefusesWhatIsNotAWholeNumber(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(8)
	for _, bad := range []string{`{"cluster":"atelier","brokers":["1",2]}`, `{"cluster":"atelier","brokers":[1.9]}`, `{"cluster":"atelier","brokers":[1,true]}`, `{"cluster":"atelier","brokers":"1"}`} {
		if _, err := b.cat.Run(context.Background(), b.env(operator), "plan_demote", json.RawMessage(bad)); err == nil {
			t.Errorf("plan_demote %s: accepted", bad)
		}
	}
	if out := b.run("plan_demote", `{"cluster":"atelier","brokers":[2,1,2]}`); out["kind"] != "placement.leaders" {
		t.Errorf("a list of whole numbers is refused: %v", out)
	}
}
