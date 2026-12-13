package clusters

import (
	"encoding/json"
	"testing"
)

// "Tout marquer comme vu": every alert going on of the cluster is seen by the caller, once; a closed one and
// another cluster's are left alone; an unknown cluster is not found.
func TestAlertsSeenAll(t *testing.T) {
	r := newRig(t)
	now := r.clk.Now().UnixMilli()
	a, b := r.openEp("demo", "p1", now-2000), r.openEp("demo", "p2", now-1000)
	other := r.openEp("elsewhere", "p3", now-1000)
	closed := r.openEp("demo", "p4", now-3000)
	st := r.server.Store()
	if _, err := st.Meta.Exec(`UPDATE alert_episode SET closed_ms = ? WHERE id = ?`, now, closed); err != nil {
		t.Fatal(err)
	}
	status, body := r.post("/api/v1/alerts/seen", map[string]any{"cluster": "demo"})
	var out struct {
		Marked int `json:"marked"`
	}
	if err := json.Unmarshal(body, &out); err != nil || status != 200 || out.Marked != 2 {
		t.Fatalf("first: %d %s", status, body)
	}
	seen, _ := st.SeenBy(r.ctx, []int64{a, b, other, closed})
	if len(seen[a]) != 1 || len(seen[b]) != 1 || len(seen[other]) != 0 || len(seen[closed]) != 0 {
		t.Fatalf("seen: %+v", seen)
	}
	first := seen[a][0].At
	r.clk.Advance(1000)
	status, body = r.post("/api/v1/alerts/seen", map[string]any{"cluster": "demo"})
	if err := json.Unmarshal(body, &out); err != nil || status != 200 || out.Marked != 0 {
		t.Fatalf("again: %d %s", status, body)
	}
	if again, _ := st.SeenBy(r.ctx, []int64{a}); again[a][0].At != first {
		t.Errorf("first time lost: %+v", again)
	}
	if status, _ := r.post("/api/v1/alerts/seen", map[string]any{"cluster": "nope"}); status != 404 {
		t.Errorf("unknown cluster: %d", status)
	}
}
