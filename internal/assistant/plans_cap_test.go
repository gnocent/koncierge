package assistant

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/config"
)

func warned(out map[string]any, code string) (string, bool) {
	list, _ := out["warnings"].([]any)
	for _, w := range list {
		if m, _ := w.(map[string]any); m["code"] == code {
			d, _ := m["detail"].(string)
			return d, true
		}
	}
	return "", false
}

// A rebalance prepared with a ceiling of CPU or network says which brokers it left out of the
// destinations, with what was measured; with no measure to read, that the ceiling is inactive.
func TestPlanRebalanceWithCeilings(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: agents\n    metrics: {sim: true}\n    hosts: {sim: true}\n    actions: {enabled: true}\n"+
		"  - id: plain\n    sim: small\n    actions: {enabled: true}\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	ctx := context.Background()
	for range 3 {
		for _, c := range b.reg.List() {
			c.Collector().CollectTopology(ctx)
			c.Collector().CollectOffsets(ctx)
			c.Collector().CollectBrokerAgents(ctx)
			c.Collector().CollectHostAgents(ctx)
		}
		b.clk.Advance(time.Minute)
	}
	out := b.run("plan_rebalance", `{"cluster":"demo","cap_cpu_pct":40}`)
	// Broker 4 is over by its own process; 2 (no CPU metric) and 3 (silent) fall back on their host, which is over too.
	if d, ok := warned(out, "cap_excluded"); !ok || d != "2, 3, 4" {
		t.Fatalf("warnings %v", out["warnings"])
	}
	capped, _ := out["capped"].([]any)
	if len(capped) != 3 || capped[0].(map[string]any)["metric"] != "host.cpu_busy" || capped[2].(map[string]any)["metric"] != "process_cpu" || capped[0].(map[string]any)["cap"] != 0.4 {
		t.Errorf("capped: %v", out["capped"])
	}
	if out := b.run("plan_rebalance", `{"cluster":"demo"}`); out["capped"] != nil {
		t.Errorf("without ceiling: %v", out["capped"])
	}
	if d, ok := warned(b.run("plan_rebalance", `{"cluster":"demo","cap_net_mib":0.000001}`), "cap_excluded"); !ok || d == "" {
		t.Errorf("network ceiling: %v", d)
	}
	if d, ok := warned(b.run("plan_rebalance", `{"cluster":"plain","cap_cpu_pct":40,"cap_net_mib":10}`), "cap_inactive"); !ok || d != "cap_cpu,cap_net" {
		t.Errorf("no agents: %q %v", d, ok)
	}
}
