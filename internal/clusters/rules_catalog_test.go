package clusters

import "testing"

// The catalog of the editor says which metrics keep a series, may be relative, and may be compared with the other brokers of the rack.
func TestRuleCatalogSaysPeersAndTheNewMetrics(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	var out ruleCatalog
	if status := r.get("/api/v1/rules/catalog", &out); status != 200 {
		t.Fatalf("catalog: %d", status)
	}
	by := map[string]ruleMetricOut{}
	for _, m := range out.Metrics {
		by[m.Name] = m
	}
	for _, name := range []string{"broker.produce_p99_ms", "broker.produce_failed_ratio", "broker.fd_used_ratio", "broker.open_fds"} {
		if m := by[name]; !m.Peers || !m.Series || !m.Relative {
			t.Errorf("%s: %+v", name, m)
		}
	}
	for _, name := range []string{"host.cpu_busy", "group.lag_messages", "topic.bytes", "topic.fill_ratio"} {
		if by[name].Peers {
			t.Errorf("%s compares with the rack", name)
		}
	}
	if m := by["topic.fill_ratio"]; m.Series || m.Relative || m.Unit != "ratio" {
		t.Errorf("topic.fill_ratio keeps no series: %+v", m)
	}
}
