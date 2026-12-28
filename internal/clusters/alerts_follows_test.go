package clusters

import (
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// Each alert says the episode of the root it follows, a closed one included: by the written link, else by time.
func TestAlertListSaysWhatItFollows(t *testing.T) {
	r := rigRules(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: retard\n")
	st := r.server.Store()
	const hour = 3_600_000
	root := r.openEp("demo", "broker_lost:7", 10*hour)
	if _, err := st.Meta.Exec(`UPDATE alert_episode SET closed_ms = ?, kind = ? WHERE id = ?`, 10*hour+120_000, diag.KindBrokerLost, root); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Meta.Exec(`DELETE FROM alert WHERE id = 'broker_lost:7'`); err != nil {
		t.Fatal(err)
	}
	put := func(a store.Alert) {
		a.Cluster, a.Severity, a.Total = "demo", "warn", 1
		if err := st.PutAlert(r.ctx, a); err != nil {
			t.Fatal(err)
		}
		if _, err := st.EnsureEpisode(r.ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	put(store.Alert{ID: "near", Kind: diag.KindOutOfISR, Since: 10*hour + 60_000})
	// Opened after the root was over: no link.
	put(store.Alert{ID: "late", Kind: diag.KindOutOfISR, Since: 10*hour + 180_000})
	put(store.Alert{ID: "far", Kind: diag.KindDiskFull, Since: 12 * hour})
	put(store.Alert{ID: "linked", Kind: diag.KindGrowingLag, Since: 12 * hour, Link: store.AlertLink{Root: "broker_lost:7", Episode: root}})
	var out struct {
		Items []struct {
			ID      string      `json:"id"`
			Follows *followsOut `json:"follows"`
		} `json:"items"`
	}
	if s := r.get("/api/v1/alerts?cluster=demo", &out); s != 200 {
		t.Fatal(s)
	}
	got := map[string]followsOut{}
	for _, a := range out.Items {
		if a.Follows != nil {
			got[a.ID] = *a.Follows
		}
	}
	if len(got) != 2 || got["near"] != (followsOut{root, "time"}) || got["linked"] != (followsOut{root, "established"}) {
		t.Errorf("follows: %+v", got)
	}
}
