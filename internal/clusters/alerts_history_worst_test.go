package clusters

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

// Gravity, count and figures have no history: judged in the past, they are said as the worst of the episode, and
// the figures are left out.
func TestHistorySaysWhatItCannotTellOfThePast(t *testing.T) {
	r := rigRules(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: retard\n")
	st := r.server.Store()
	now := r.clk.Now().UnixMilli()
	const hour = 3_600_000
	id := r.openEp("demo", "p1", now-3*hour)
	if _, err := st.Meta.Exec(`UPDATE alert_episode SET subject = '', total_peak = 4, measures = '[{"name":"a","value":1}]' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	type row struct {
		AtWorst  bool            `json:"at_worst"`
		Total    int             `json:"total"`
		Object   alertObject     `json:"object"`
		Measures json.RawMessage `json:"measures"`
		Status   string          `json:"status"`
		Closed   int64           `json:"closed"`
		Taken    *takenOut       `json:"taken"`
		Seen     []any           `json:"seen"`
	}
	read := func(to int64) row {
		var out struct {
			Episodes []row `json:"episodes"`
		}
		if s := r.get(fmt.Sprintf("/api/v1/alerts/history?cluster=demo&from=%d&to=%d", now-48*hour, to), &out); s != 200 || len(out.Episodes) != 1 {
			t.Fatal(s, out.Episodes)
		}
		return out.Episodes[0]
	}
	live := func(e row) bool { return !e.AtWorst && e.Total == 1 && e.Object.N == 1 && e.Measures != nil }
	past := func(e row) bool {
		return e.AtWorst && e.Total == 4 && e.Object.N == 4 && e.Object.Name == "" && e.Measures == nil
	}
	if e := read(now - time.Second.Milliseconds()); !live(e) {
		t.Errorf("going on, read now: %+v", e)
	}
	if e := read(now - 2*hour); !past(e) {
		t.Errorf("going on, read in the past: %+v", e)
	}
	if _, err := st.Meta.Exec(`UPDATE alert_episode SET closed_ms = ?, total = 1, items = '["p1"]', taken_by = 'ann', taken_ms = ? WHERE id = ?`, now-hour, now-hour, id); err != nil {
		t.Fatal(err)
	}
	if _, err := st.MarkSeen(r.ctx, id, "bob", now-hour); err != nil {
		t.Fatal(err)
	}
	if e := read(now - 2*hour); !past(e) || e.Status != "not_seen" || e.Closed != 0 || e.Taken != nil || len(e.Seen) != 0 {
		t.Errorf("closed after: %+v", e)
	}
	if e := read(now - hour/2); !live(e) || e.Status != "closed" {
		t.Errorf("closed before: %+v", e)
	}
}
