package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// Each alert says what it is about, one object by name or how many, and what silences it.
func TestAlertListSaysObjectAndSilence(t *testing.T) {
	r := rigRules(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: retard\n")
	st := r.server.Store()
	put := func(id, kind, subject string, total int, items ...string) {
		if err := st.PutAlert(r.ctx, store.Alert{Cluster: "demo", ID: id, Kind: kind, Severity: "warn", Subject: subject, Total: total, Items: items, Since: 1}); err != nil {
			t.Fatal(err)
		}
	}
	put("lag", diag.KindGrowingLag, "", 5, "g1", "g2")
	put("one", diag.KindGrowingLag, "", 1, "g1")
	put("rack", diag.KindRackLost, "dc-b", 9, "t1")
	put("machine", diag.KindMachineLost, "kafka-a", 0)
	until := r.clk.Now().UnixMilli() + 60_000
	sil, err := st.AddSilence(r.ctx, store.Silence{Cluster: "demo", Object: "g1", Until: until, Author: "me", Reason: "known"})
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Items []alertView `json:"items"`
	}
	if s := r.get("/api/v1/alerts?cluster=demo", &out); s != 200 {
		t.Fatal(s)
	}
	objects := map[string]alertObject{}
	for _, a := range out.Items {
		objects[a.ID] = a.Object
		if a.ID != "one" {
			if a.Silence != nil || a.Silenced {
				t.Errorf("%s is not silenced: %+v", a.ID, a.Silence)
			}
		} else if c := a.Silence; c == nil || !a.Silenced || c.Until != until || c.By != "me" || c.Reason != "known" || !slices.Equal(c.IDs, []int64{sil}) {
			t.Errorf("silence: %+v", c)
		}
	}
	for id, want := range map[string]alertObject{"lag": {"group", "", 5}, "one": {"group", "g1", 1}, "rack": {"rack", "dc-b", 9}, "machine": {"machine", "kafka-a", 1}} {
		if objects[id] != want {
			t.Errorf("%s: %+v", id, objects[id])
		}
	}
}
