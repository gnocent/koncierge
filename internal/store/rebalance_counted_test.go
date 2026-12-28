package store

import (
	"encoding/json"
	"os"
	"testing"
)

// The same table is read by web/src/lib/countedTurns.test.ts: a group has the same number of rebalances on every screen.
func TestMarkCountedFollowsTheSharedTable(t *testing.T) {
	data, err := os.ReadFile("testdata/rebalance_counted.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name   string
		Events []struct {
			At       int64    `json:"at"`
			Members  int      `json:"members"`
			Joined   []string `json:"joined"`
			Left     []string `json:"left"`
			Baseline bool     `json:"baseline"`
			Counted  bool     `json:"counted"`
		}
	}
	if err := json.Unmarshal(data, &cases); err != nil || len(cases) == 0 {
		t.Fatal("no case", err)
	}
	for _, c := range cases {
		var evs []Event
		for i, e := range c.Events {
			d, _ := json.Marshal(map[string]any{"members": e.Members, "joined": e.Joined, "left": e.Left, "baseline": e.Baseline})
			evs = append(evs, Event{ID: int64(i + 1), TsLo: e.At, TsHi: e.At, Type: EvGroupRebalanced, Subject: "g", Details: d})
		}
		// The journal hands them out newest first.
		for i, j := 0, len(evs)-1; i < j; i, j = i+1, j-1 {
			evs[i], evs[j] = evs[j], evs[i]
		}
		markCounted(evs)
		for i, e := range evs {
			if want := c.Events[len(evs)-1-i].Counted; e.Counted() != want {
				t.Errorf("%s: event %d counted %v, want %v", c.Name, len(evs)-1-i, e.Counted(), want)
			}
		}
	}
}
