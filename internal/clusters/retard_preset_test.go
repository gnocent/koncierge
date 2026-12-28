package clusters

import (
	"testing"

	"koncierge/internal/diag"
)

// retardRig reads the preset retard for six minutes: the speeds are measured on its window, and a delay is bad
// from five minutes on, which only a longer history can tell.
func retardRig(t *testing.T) (*rig, map[string]groupOut) {
	t.Helper()
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: retard\n    connect: [{name: main, sim: true}]\n")
	r.run(24)
	var l struct {
		Items []groupOut `json:"items"`
	}
	if s := r.get("/api/v1/clusters/demo/groups?limit=200", &l); s != 200 {
		t.Fatalf("groups: %d", s)
	}
	m := map[string]groupOut{}
	for _, o := range l.Items {
		m[o.Name] = o
	}
	return r, m
}

// The preset retard has a group for each slope, and the health that the classes need.
func TestThePresetRetardShowsEverySlope(t *testing.T) {
	_, groups := retardRig(t)
	for _, tc := range []struct{ name, trend, health string }{
		{"ledger-writer", diag.TrendRising, diag.StateBad},
		{"search-indexer", diag.TrendStable, diag.StateWarn},
		{"reindex-nightly", diag.TrendFalling, diag.StateBad},
		{"pricing-feed", diag.TrendStable, diag.StateOK},
		{"burst-consumer", diag.TrendRising, ""},
		{"session-export", diag.TrendRising, ""},
	} {
		g, ok := groups[tc.name]
		if !ok {
			t.Errorf("%s: not listed", tc.name)
			continue
		}
		trend := ""
		if g.CatchUp != nil {
			trend = g.CatchUp.Trend
		}
		t.Logf("%s: state %s health %s catch-up %+v", tc.name, g.State, g.Health, g.CatchUp)
		if trend != tc.trend || (tc.health != "" && g.Health != tc.health) {
			t.Errorf("%s: trend %q health %q, want %q %q", tc.name, trend, g.Health, tc.trend, tc.health)
		}
	}
	// The two measures of a rise agree here: the relevés (growing_lag) and the speeds (the slope).
	if g := groups["ledger-writer"]; !g.Growing || g.CatchUp == nil || g.CatchUp.Trend != diag.TrendRising {
		t.Errorf("ledger-writer rises on both measures: growing %v, %+v", g.Growing, g.CatchUp)
	}
	for name, state := range map[string]string{"assigning-app": "Assigning", "reconciling-app": "Reconciling", "legacy-importer": "Sleepy"} {
		if groups[name].State != state {
			t.Errorf("%s: state %q, want %q", name, groups[name].State, state)
		}
	}
	if g := groups["notifier"]; g.Health != diag.StateOK {
		t.Errorf("notifier is healthy: %+v", g)
	}
}
