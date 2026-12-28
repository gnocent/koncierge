package clusters

import (
	"fmt"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// A silence on the one object of an alert covers it in the history, as it does while it goes on.
func TestHistorySaysTheSilenceOfTheOnlyObject(t *testing.T) {
	r := rigRules(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: retard\n")
	st := r.server.Store()
	now := r.clk.Now().UnixMilli()
	id := r.openEp("demo", "p1", now-60_000)
	if _, err := st.Meta.Exec(`UPDATE alert_episode SET kind = ?, subject = '' WHERE id = ?`, diag.KindGrowingLag, id); err != nil {
		t.Fatal(err)
	}
	// Going on, its objects are those of its live row.
	if _, err := st.Meta.Exec(`UPDATE alert SET items = '["eta-predictor"]' WHERE id = 'p1'`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddSilence(r.ctx, store.Silence{Cluster: "demo", Object: "eta-predictor", Until: now + 3_600_000, Author: "ann"}); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Summary  alertsPast `json:"summary"`
		Episodes []struct {
			Silences []episodeSilenceOut `json:"silences"`
		} `json:"episodes"`
	}
	if s := r.get(fmt.Sprintf("/api/v1/alerts/history?cluster=demo&to=%d", now+1000), &out); s != 200 || len(out.Episodes) != 1 {
		t.Fatal(s, out.Episodes)
	}
	if len(out.Episodes[0].Silences) != 1 || out.Summary.Silenced != 1 {
		t.Errorf("silences %+v, silenced %d", out.Episodes[0].Silences, out.Summary.Silenced)
	}
}
