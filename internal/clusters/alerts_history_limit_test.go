package clusters

import (
	"fmt"
	"testing"
)

// The cut keeps the latest openings: an alert open since long before is said all the same, and the rest is
// read from next, with no hole.
func TestHistoryKeepsTheOldOpenAlertPastTheLimit(t *testing.T) {
	r := rigRules(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: retard\n")
	st := r.server.Store()
	now := r.clk.Now().UnixMilli()
	add := func(name, severity string, opened, closed int64) {
		if _, err := st.Meta.Exec(`INSERT INTO alert_episode(cluster, alert, kind, severity, opened_ms, closed_ms) VALUES ('demo', ?, 'disk_full', ?, ?, ?)`,
			name, severity, opened, closed); err != nil {
			t.Fatal(err)
		}
	}
	add("old", "severe", now-7_200_000, 0)
	const closed = 600
	for i := range closed {
		add(fmt.Sprintf("c%d", i), "warn", now-3_600_000+int64(i), now-1000)
	}
	type page struct {
		Episodes []struct {
			ID     int64  `json:"id"`
			Alert  string `json:"alert"`
			Status string `json:"status"`
			Closed int64  `json:"closed"`
		} `json:"episodes"`
		Truncated bool  `json:"truncated"`
		Next      int64 `json:"next"`
	}
	// The rest is read up to next, and judged where the first page was.
	read := func(to int64) page {
		var p page
		if s := r.get(fmt.Sprintf("/api/v1/alerts/history?cluster=demo&from=%d&to=%d&judged_at=%d", now-86_400_000, to, now), &p); s != 200 {
			t.Fatal(s)
		}
		return p
	}
	first := read(now)
	if len(first.Episodes) != 501 || !first.Truncated || first.Next != now-3_600_000+closed-500+1 || first.Episodes[500].Alert != "old" {
		t.Fatalf("%d %v %d", len(first.Episodes), first.Truncated, first.Next-now)
	}
	rest := read(first.Next)
	if rest.Truncated || rest.Next != 0 {
		t.Fatalf("the rest: %v %d", rest.Truncated, rest.Next)
	}
	for _, e := range rest.Episodes {
		if e.Alert != "old" && (e.Status != "closed" || e.Closed != now-1000) {
			t.Fatalf("%s: %q, closed %d", e.Alert, e.Status, e.Closed)
		}
	}
	seen := map[int64]bool{}
	for _, p := range []page{first, rest} {
		ids := map[int64]bool{}
		for _, e := range p.Episodes {
			if ids[e.ID] {
				t.Fatalf("twice in a page: %s", e.Alert)
			}
			ids[e.ID], seen[e.ID] = true, true
		}
	}
	if len(seen) != closed+1 {
		t.Errorf("%d episodes read, %d asked for", len(seen), closed+1)
	}
}
