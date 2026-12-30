package clusters

import (
	"context"
	"encoding/json"
	"testing"

	"koncierge/internal/api"
	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/store"
)

// A failed gesture that Kafka did not answer is told apart from one Kafka refused: its entry says unsure, and the counts of the rows,
// of the natures and of the cells leave it out of the failures, on the three routes.
func TestGestureUnsureCounts(t *testing.T) {
	r := sharedRolesRig(t)
	alice := r.must("alice", ldaptest.AlicePassword)
	now := r.clk.Now().UnixMilli()
	var unsureID, failedID int64
	for _, e := range []struct{ action, details string }{
		{"action.failed.topic.create", `{"error":"deadline","state":"unknown"}`},
		{"action.failed.topic.create", `{"error":"POLICY_VIOLATION"}`},
		{"action.partial.offsets.reset", `{"state":"unknown"}`},
		{"action.topic.config", `{"state":"unknown"}`},
	} {
		res, err := r.st.Meta.Exec(`INSERT INTO audit(ts, actor, action, target, details) VALUES (?, 'carol', ?, 'e/orders', ?)`, now-1000, e.action, e.details)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		if unsureID == 0 {
			unsureID = id
		} else if failedID == 0 {
			failedID = id
		}
	}
	if gestureUnsure(store.AuditEntry{Action: "action.topic.config", Details: json.RawMessage(`{"state":"unknown"}`)}) {
		t.Error("a gesture that did not fail is not unsure")
	}
	r.clk.Advance(1000)

	// Rows, by the function both journals use.
	h := &handlers{s: r.server, reg: r.reg}
	a, err := h.gestureRows(context.Background(), api.AuditReader{}, gestureRowsQuery{show: api.ShowAll, rows: 12, cols: 60, from: now - 3600_000, to: now + 2000, accounts: map[string]string{"carol": "carol"}})
	if err != nil {
		t.Fatal(err)
	}
	row := a.Rows[0]
	if a.Natures["failed"] != 1 || a.Natures["unsure"] != 2 || row.Failed != 1 || row.Unsure != 2 || row.Total != 4 {
		t.Errorf("rows: natures %v, row %+v", a.Natures, row.gestureCounts)
	}
	var inCells, unsureCells int64
	for _, c := range append(row.Cells, row.Inner...) {
		inCells += c[2]
		unsureCells += c[4]
	}
	if inCells != 1 || unsureCells != 2 {
		t.Errorf("the cells count %d failures and %d unsure, want 1 and 2", inCells, unsureCells)
	}
	for _, it := range row.Items {
		if it.Unsure != (it.ID != failedID && it.Action != "action.topic.config") || !it.Failed && it.Action != "action.topic.config" {
			t.Errorf("item %+v", it)
		}
	}

	// The lanes of the cluster.
	status, out := alice.do("GET", "/api/v1/clusters/e/chronicle/lanes", nil)
	var lanes struct {
		Gestures struct {
			Cells [][5]int64 `json:"cells"`
			Inner [][5]int64 `json:"inner"`
			Items []struct {
				ID     int64 `json:"id"`
				Failed bool  `json:"failed"`
				Unsure bool  `json:"unsure"`
			} `json:"items"`
		} `json:"gestures"`
	}
	if err := json.Unmarshal([]byte(out), &lanes); err != nil || status != 200 {
		t.Fatalf("lanes: %d %s", status, out)
	}
	var failures, without int64
	for _, c := range append(lanes.Gestures.Cells, lanes.Gestures.Inner...) {
		failures += c[2]
		without += c[4]
	}
	unsure := 0
	for _, it := range lanes.Gestures.Items {
		if it.Unsure {
			unsure++
			if !it.Failed || it.ID == failedID {
				t.Errorf("lanes: item %+v", it)
			}
		}
	}
	if failures != 1 || without != 2 || unsure != 2 {
		t.Errorf("lanes: %d failures and %d unsure in the cells, %d unsure: %s", failures, without, unsure, out)
	}

	// One entry.
	for id, want := range map[int64]bool{unsureID: true, failedID: false} {
		status, out := alice.do("GET", "/api/v1/clusters/e/chronicle/gestures/"+itoa(id), nil)
		var d struct {
			Entry struct {
				Failed bool `json:"failed"`
				Unsure bool `json:"unsure"`
			} `json:"entry"`
		}
		if err := json.Unmarshal([]byte(out), &d); err != nil || status != 200 || d.Entry.Unsure != want || !d.Entry.Failed {
			t.Errorf("entry %d: %d %s", id, status, out)
		}
	}
}
