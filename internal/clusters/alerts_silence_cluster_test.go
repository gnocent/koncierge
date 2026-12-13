package clusters

import "testing"

// A silence without an object covers the whole cluster, is traced with who and until when, and is lifted as any other.
func TestSilenceWholeCluster(t *testing.T) {
	r := newRig(t)
	status, body := r.post("/api/v1/alerts/silences", map[string]any{"cluster": "demo", "minutes": 60, "reason": "maintenance"})
	if status != 201 {
		t.Fatalf("add: %d %s", status, body)
	}
	var out alertsOut
	r.get("/api/v1/alerts?cluster=demo", &out)
	if len(out.Silences) != 1 || out.Silences[0].Object != "" || out.Silences[0].Author == "" || out.Silences[0].Until != r.clk.Now().UnixMilli()+3600_000 {
		t.Fatalf("silences: %+v", out.Silences)
	}
	entries, _ := r.server.Store().AuditsOf(r.ctx, "demo/", 10, 0)
	if len(entries) != 1 || entries[0].Action != "alert.silence" {
		t.Errorf("journal: %+v", entries)
	}
}
