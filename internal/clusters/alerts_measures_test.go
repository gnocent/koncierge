package clusters

import (
	"testing"
)

// An episode says the worst it measured, and nothing when it measured nothing.
func TestAlertHistorySaysTheMeasures(t *testing.T) {
	r := rigRules(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: retard\n")
	st := r.server.Store()
	now := r.clk.Now().UnixMilli()
	with := r.openEp("demo", "disk_full:x", now-10)
	r.openEp("demo", "disk_full:y", now-20)
	if err := st.KeepMeasures(r.ctx, with, func([]byte) []byte { return []byte(`[{"name":"x","what":"used","value":0.96,"unit":"ratio"}]`) }); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Episodes []struct {
			ID       int64          `json:"id"`
			Measures []NamedMeasure `json:"measures"`
		} `json:"episodes"`
	}
	if s := r.get("/api/v1/alerts/history?cluster=demo", &out); s != 200 || len(out.Episodes) != 2 {
		t.Fatal(s, out)
	}
	for _, e := range out.Episodes {
		if e.ID == with && (len(e.Measures) != 1 || e.Measures[0].Name != "x" || e.Measures[0].Value != 0.96) || e.ID != with && e.Measures != nil {
			t.Errorf("%d: %+v", e.ID, e.Measures)
		}
	}
}
