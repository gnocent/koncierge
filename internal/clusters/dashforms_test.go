package clusters

import (
	"testing"

	"koncierge/internal/dashboard"
)

// The three forms of the new tracks are routed to their own function: a block of each is answered 200 at its form with its unit.
func TestDashboardDataNewFormsAreRouted(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	cases := []struct {
		form string
		b    map[string]any
	}{
		{"multiples", dataBlock("multiples", "topic_size", "each", "1h", "orders", "payments")},
		{"treemap", dataBlock("treemap", "topic_size", "each", "24h", "orders", "payments")},
		{"topology", map[string]any{"form": "topology", "clusters": []string{"demo"}, "object": "broker",
			"selection": map[string]any{"mode": "all"}, "measure": "broker_disk", "reduce": "each", "window": "now"}},
	}
	for _, c := range cases {
		code, a, body := r.data(dashAlice, "n-"+c.form, c.b)
		if code != 200 || a.Form != c.form || a.Unit == "" || a.Objects == nil {
			t.Errorf("%s: %d %s", c.form, code, body)
		}
	}
	// the selection all on the brokers is resolved to every broker before the form is called
	h := &handlers{s: r.server, reg: r.reg}
	names, _, _, err := h.resolveRender(r.ctx, dashboard.Block{Clusters: []string{"demo"}, Object: "broker", Select: dashboard.Selection{Mode: "all"}})
	if err != nil || len(names) < 2 {
		t.Errorf("all brokers: %v %v", names, err)
	}
}
