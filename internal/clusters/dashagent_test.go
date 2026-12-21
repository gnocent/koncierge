package clusters

import (
	"testing"

	"koncierge/internal/dashboard"
)

func agentBlock(object, measure string) dashboard.Block {
	return dashboard.Block{ID: "a1", Form: "bars", Clusters: []string{"demo"}, Object: object, Measure: measure, Reduce: "each", Window: "now",
		Select: dashboard.Selection{Mode: "names", Names: []string{"no-such-one"}}}
}

// A measure of an agent on a cluster that reads no such agent is refused with the code agent, before the names are resolved.
func TestAgentMeasureWithoutAgentIsRefusedBeforeResolution(t *testing.T) {
	r := newRig(t)
	h := &handlers{s: r.server, reg: r.reg}
	for _, b := range []dashboard.Block{agentBlock(dashboard.ObjBroker, "broker_process_cpu"), agentBlock(dashboard.ObjHost, "host_cpu_busy")} {
		_, err := h.prepareBlock(r.ctx, "", b)
		if err == nil || dashboard.CodeOf(err).Code != dashboard.CodeAgent {
			t.Errorf("%s: want the code agent, got %v", b.Measure, err)
		}
	}
}

// An agent that is plugged in but has not answered is not a refusal: there is just no measure yet.
func TestAgentMeasureWithAMuteAgentIsNotRefused(t *testing.T) {
	r := rigWith(t, agentsYAML)
	h := &handlers{s: r.server, reg: r.reg}
	for _, b := range []dashboard.Block{agentBlock(dashboard.ObjBroker, "broker_process_cpu"), agentBlock(dashboard.ObjHost, "host_cpu_busy")} {
		b.Form, b.Window, b.Select = "multiples", "1h", dashboard.Selection{Mode: "all"}
		if _, err := h.prepareBlock(r.ctx, "", b); err != nil {
			t.Errorf("%s: %v", b.Measure, err)
		}
	}
}
