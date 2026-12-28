package rules

import "testing"

func TestTrackerKeepsTheLastReadings(t *testing.T) {
	r := &Rule{Name: "x", Op: ">", Value: 10}
	var tr Tracker
	check := func(tr *Tracker, objects int, at, measured int64) {
		t.Helper()
		rds, a, m := tr.Last(r)
		if len(rds) != objects || a != at || m != measured {
			t.Errorf("%d readings at %d, measured %d, want %d, %d, %d", len(rds), a, m, objects, at, measured)
		}
	}
	check(&tr, 0, 0, 0)
	// Those under the threshold are kept too.
	tr.Step(r, 1000, []Reading{{Object: "a", Value: 20}, {Object: "b", Value: 1}})
	check(&tr, 2, 1000, 1000)
	tr.Step(r, 2000, nil)
	check(&tr, 0, 2000, 1000)
	var next Tracker
	next.Carry(&tr, func(string) bool { return true })
	check(&next, 0, 2000, 1000)
	var other Tracker
	other.Carry(&tr, func(string) bool { return false })
	check(&other, 0, 0, 0)
}
