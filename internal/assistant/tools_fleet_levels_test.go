package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// list_clusters gives the strip of the levels, the rates and the topology of a cluster, as the API does. The rates are
// refreshed in the background: the first call starts the refresh, the next one carries them.
func TestListClustersGivesLevelsRatesAndTopology(t *testing.T) {
	b := fleetBench(t)
	b.run("list_clusters", `{"q":"prod"}`)
	for _, cl := range b.reg.List() {
		cl.SettleRates()
	}
	c := b.run("list_clusters", `{"q":"prod"}`)["clusters"].([]any)[0].(map[string]any)
	strip, _ := c["levels_strip"].(map[string]any)
	if strip == nil || strip["span"] != "24h" {
		t.Fatalf("levels_strip: %v", c["levels_strip"])
	}
	if slots, _ := strip["slots"].([]any); len(slots) != 48 {
		t.Errorf("24h slots: %d", len(slots))
	}
	if c["rates"] == nil || c["topology"] == nil {
		t.Errorf("rates %v topology %v", c["rates"], c["topology"])
	}
}

func TestListClustersSpan7dGives56Slots(t *testing.T) {
	b := fleetBench(t)
	c := b.run("list_clusters", `{"q":"prod","span":"7d"}`)["clusters"].([]any)[0].(map[string]any)
	strip, _ := c["levels_strip"].(map[string]any)
	if slots, _ := strip["slots"].([]any); strip["span"] != "7d" || len(slots) != 56 {
		t.Errorf("7d strip: %v", strip)
	}
}

func TestListClustersRefusesAnInvalidSpan(t *testing.T) {
	b := fleetBench(t)
	_, err := b.cat.Run(context.Background(), b.env(operator), "list_clusters", json.RawMessage(`{"span":"30d"}`))
	if err == nil || !strings.Contains(err.Error(), "24h or 7d") {
		t.Errorf("span 30d: %v", err)
	}
}
