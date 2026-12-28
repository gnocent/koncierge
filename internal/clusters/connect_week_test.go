package clusters

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"
)

// The week of a line of the list is the history of the connector over the same 7 days.
func TestWeekMatchesTheHistory(t *testing.T) {
	h := newHistoryRig(t)
	c := h.cluster()
	c.ReadConnectNow(t.Context())
	day := int64(24 * 3600 * 1000)
	start := h.clk.Now().UnixMilli()
	event := func(name, typ string, at int64, state, task string) {
		t.Helper()
		if _, err := c.History().RecordEvent(t.Context(), typ, "info", "main/"+name, 0, map[string]any{"read_lo": at - 30_000, "read_hi": at,
			"after": map[string]any{"state": state, "tasks": []map[string]any{{"id": 0, "state": task, "worker": "w"}}}}); err != nil {
			t.Fatal(err)
		}
	}
	event("warehouse-sink", "connector.failed", start+day, "RUNNING", "FAILED")
	event("warehouse-sink", "connector.recovered", start+2*day, "RUNNING", "RUNNING")
	event("warehouse-sink", "connector.state_changed", start+3*day, "PAUSED", "PAUSED")
	h.clk.Set(time.UnixMilli(start + 5*day)) // no reading since: a reading now would write a gap over the whole week
	h.oscar = h.must("oscar", localPassword) // the session of before is days old

	status, body := h.oscar.do("GET", "/api/v1/clusters/a/connect?week=1", nil)
	var list connectListOut
	if err := json.Unmarshal([]byte(body), &list); status != 200 || err != nil {
		t.Fatal(status, err, body)
	}
	now := h.clk.Now().UnixMilli()
	for _, it := range list.Items {
		status, body := h.oscar.do("GET", fmt.Sprintf("/api/v1/clusters/a/connect/main/%s/history?from=%d&to=%d", it.Name, now-weekSpan, now), nil)
		var hist connectHistoryOut
		if err := json.Unmarshal([]byte(body), &hist); status != 200 || err != nil {
			t.Fatal(status, err, body)
		}
		if want := weekSegments(hist.Segments); len(it.Week) == 0 || !reflect.DeepEqual(it.Week, want) {
			t.Errorf("%s: week %+v, history %+v", it.Name, it.Week, want)
		}
		if it.Name == "warehouse-sink" {
			states := []string{}
			for _, s := range it.Week {
				states = append(states, s.State)
			}
			if len(states) < 4 || !reflect.DeepEqual(states[len(states)-4:], []string{"RUNNING", "FAILED", "RUNNING", "PAUSED"}) {
				t.Errorf("states: %v", states)
			}
		}
	}
	_, body = h.oscar.do("GET", "/api/v1/clusters/a/connect", nil)
	list = connectListOut{}
	json.Unmarshal([]byte(body), &list)
	if len(list.Items) == 0 || list.Items[0].Week != nil {
		t.Errorf("not asked: %+v", list.Items)
	}
}
