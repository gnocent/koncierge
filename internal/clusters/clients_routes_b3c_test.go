package clusters

import "testing"

// The values the page needs beside the follow: the spans of the gone, the count that says "changing", the start of Koncierge while
// "gone" waits, and none of them when they do not apply (the key is absent).
func TestClientsRoutesFollowValues(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    sim: clients\n")
	r.play(3)
	var early map[string]any
	if s := r.get("/api/v1/clusters/demo/groups/checkout-api", &struct {
		Clients *map[string]any `json:"clients"`
	}{Clients: &early}); s != 200 {
		t.Fatalf("early: %d", s)
	}
	if early["gone_from_ms"] == nil || early["started_ms"] == nil {
		t.Errorf("in the window, the start is told: %v", early)
	}
	for _, k := range []string{"new_24h", "read_ms", "gone_min_ms", "gone_max_ms"} {
		if _, ok := early[k]; ok {
			t.Errorf("%s present when it does not apply: %v", k, early)
		}
	}
	r.play(235)
	get := func(group string) map[string]any {
		var m map[string]any
		if s := r.get("/api/v1/clusters/demo/groups/"+group, &struct {
			Clients *map[string]any `json:"clients"`
		}{Clients: &m}); s != 200 {
			t.Fatalf("%s: %d", group, s)
		}
		return m
	}
	week := float64(7 * 24 * 3600_000)
	if g := get("report-builder"); g["gone_min_ms"] == nil || g["gone_min_ms"].(float64) < week || g["gone_max_ms"].(float64) < g["gone_min_ms"].(float64) || g["started_ms"] != nil {
		t.Errorf("gone: %v", g)
	}
	if g := get("event-fanout"); g["new_24h"] == nil || g["new_24h"].(float64) < 10 {
		t.Errorf("churning: %v", g)
	}
	g := get("checkout-api")
	for _, k := range []string{"new_24h", "read_ms", "started_ms", "gone_min_ms", "gone_max_ms"} {
		if _, ok := g[k]; ok {
			t.Errorf("%s present when it does not apply: %v", k, g)
		}
	}
	var topo struct {
		GoneHosts []struct {
			SpanMs int64 `json:"span_ms"`
		} `json:"gone_hosts"`
		GoneMinMs int64 `json:"gone_min_ms"`
		GoneMaxMs int64 `json:"gone_max_ms"`
	}
	if s := r.get("/api/v1/clusters/demo/consumers/topology", &topo); s != 200 || len(topo.GoneHosts) == 0 {
		t.Fatalf("topology: %d %+v", s, topo)
	}
	lo, hi := topo.GoneHosts[0].SpanMs, topo.GoneHosts[0].SpanMs
	for _, h := range topo.GoneHosts {
		lo, hi = min(lo, h.SpanMs), max(hi, h.SpanMs)
	}
	if topo.GoneMinMs != lo || topo.GoneMaxMs != hi {
		t.Errorf("spans of the addresses gone: %d..%d, want %d..%d", topo.GoneMinMs, topo.GoneMaxMs, lo, hi)
	}
}
