package clusters

import (
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// After a succession the alert keeps the old root; the diagnosis gives the new one. Same Link.Opened: the link is kept under the new
// root. A different opening, or no succession, changes nothing.
func TestTiedRootsAcceptsASuccessionOfTheSameOpening(t *testing.T) {
	mk := func(id, root string, opened int64, notified int64) store.Alert {
		a := store.Alert{ID: id, Notified: notified}
		a.Link.Root, a.Link.Opened = root, opened
		return a
	}
	as := []store.Alert{
		mk("old", "", 100, 1), mk("new", "", 100, 1), mk("other", "", 200, 1),
		mk("child", "old", 0, 1), mk("child2", "other", 0, 1), mk("fresh", "", 0, 0),
	}
	memo := &fleetMemo{}
	for _, id := range []string{"child", "child2"} {
		memo.Issues = append(memo.Issues, FleetIssue{Issue: diag.Issue{ID: id, Link: &diag.LinkTo{Root: "new"}}})
	}
	got := tiedRoots(as, memo)
	if got["child"] != "new" {
		t.Errorf("same opening: %q, want new", got["child"])
	}
	if got["child2"] != "other" {
		t.Errorf("another opening: %q, want other", got["child2"])
	}
	if _, ok := got["fresh"]; ok {
		t.Error("an alert not announced is not tied")
	}
}
