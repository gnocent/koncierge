package clusters

import "testing"

// H: the largest date is kept (a group that announces less later does not bring it back); 0 announced is a date, not unknown.
func TestConnectHealthUnassignedDueIsTheLargestDate(t *testing.T) {
	const m = 60 * 1000
	g := func(ms int64) *workerGroup { return &workerGroup{DelayMs: ms, DelayRead: true} }
	first := connectReading{unassignedSince: 10 * m}
	first.unassignedDue = foldUnassignedDue(connectReading{}, first, nil, 10*m) // not known: 5 min from the first sight
	if first.unassignedDue != 15*m {
		t.Fatalf("due %d", first.unassignedDue)
	}
	next := first
	next.unassignedDue = foldUnassignedDue(first, next, g(0), 14*m) // now announced 0: the earlier date stays
	if next.unassignedDue != 15*m {
		t.Errorf("due %d, want the largest date", next.unassignedDue)
	}
	next.unassignedDue = foldUnassignedDue(first, next, g(8*m), 14*m) // 8 min left at 14: 22
	if next.unassignedDue != 22*m {
		t.Errorf("due %d, want 22 min", next.unassignedDue)
	}
	next.okAt = 22*m + unassignedGrace
	if unassignedBlocked(next) {
		t.Error("blocked at the date plus the grace")
	}
	next.okAt++
	if !unassignedBlocked(next) {
		t.Error("not blocked past the date plus the grace")
	}
	// A new episode: 0 announced is its date, now, not the default delay.
	fresh := foldUnassignedDue(next, connectReading{unassignedSince: 40 * m}, g(0), 40*m)
	if fresh != 40*m {
		t.Errorf("fresh %d", fresh)
	}
	zero := connectReading{unassignedSince: 40 * m, unassignedDue: fresh, okAt: 41*m + 1}
	if !unassignedBlocked(zero) {
		t.Error("a 0 announced was taken for unknown")
	}
}
