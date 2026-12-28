package clusters

import (
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

func TestProblemSinceIsTheStartOfTheProblemWhenOlderThanTheAlert(t *testing.T) {
	r := newRig(t)
	r.c.fleet.Store(&fleetMemo{At: 9, State: StateOK, Issues: []FleetIssue{
		{Issue: diag.Issue{ID: "growing_lag:g", Since: 50}}, {Issue: diag.Issue{ID: "disk_full:b", Since: 300}}, {Issue: diag.Issue{ID: "no_since:x"}}}})
	for _, tc := range []struct {
		a    store.Alert
		want int64
	}{
		{store.Alert{ID: "growing_lag:g", Since: 100}, 50},           // the lag rose before the alert opened
		{store.Alert{ID: "disk_full:b", Since: 100}, 0},              // the alert is older than what the problem says: nothing more to tell
		{store.Alert{ID: "no_since:x", Since: 100}, 0},               // no start known
		{store.Alert{ID: "growing_lag:g", Since: 100, Gone: 120}, 0}, // gone: no problem going on
		{store.Alert{ID: "other:y", Since: 100}, 0},                  // not in the memo
	} {
		if got := r.c.problemSince(tc.a); got != tc.want {
			t.Errorf("%s: %d, want %d", tc.a.ID, got, tc.want)
		}
	}
}
