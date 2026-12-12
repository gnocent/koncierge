package rules

import (
	"testing"
	"time"
)

func addedRule(t *testing.T, wait time.Duration) *Rule {
	t.Helper()
	s := Spec{Name: "busy", Metric: HostCPUBusy, Op: ">", Value: f(0.9), For: wait,
		And: []Condition{{Metric: HostMemoryUsed, Op: ">=", Value: f(0.85)}, {Metric: HostNetReceive, Op: ">", Value: f(100)}}}
	r, err := Compile(s)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func rd(obj string, v float64, added ...*float64) Reading {
	return Reading{Object: obj, Value: v, Added: added}
}

// The rule holds for an object only when all its conditions hold at once.
func TestAllTheConditionsMustHoldAtOnce(t *testing.T) {
	r := addedRule(t, 0)
	for name, tc := range map[string]struct {
		rd   Reading
		want bool
	}{
		"all hold":        {rd("h", 0.95, f(0.9), f(200)), true},
		"main fails":      {rd("h", 0.5, f(0.9), f(200)), false},
		"first fails":     {rd("h", 0.95, f(0.5), f(200)), false},
		"second fails":    {rd("h", 0.95, f(0.9), f(50)), false},
		"at the limit":    {rd("h", 0.95, f(0.85), f(200)), true},
		"strict at limit": {rd("h", 0.95, f(0.9), f(100)), false},
	} {
		var tr Tracker
		hits := tr.Step(r, at(0), []Reading{tc.rd})
		if (len(hits) == 1) != tc.want {
			t.Errorf("%s: hits %v, want in: %v", name, hits, tc.want)
		}
	}
}

// A value that is absent for a condition is no crossing: the object does not enter, and one that is in leaves after the
// duration, with the last values that held.
func TestAnAbsentValueOfAnAddedConditionIsNoCrossing(t *testing.T) {
	r := addedRule(t, 0)
	for name, row := range map[string]Reading{
		"nil value":  rd("h", 0.99, nil, f(200)),
		"nil second": rd("h", 0.99, f(0.9), nil),
		"no list":    rd("h", 0.99),
		"too short":  rd("h", 0.99, f(0.9)),
	} {
		var tr Tracker
		if hits := tr.Step(r, at(0), []Reading{row}); len(hits) != 0 {
			t.Errorf("%s: entered %v", name, hits)
		}
	}

	r = addedRule(t, 2*time.Minute)
	var tr Tracker
	full := rd("h", 0.95, f(0.9), f(200))
	tr.Step(r, at(0), []Reading{full})
	if hits := tr.Step(r, at(2), []Reading{full}); len(hits) != 1 || len(hits[0].Added) != 2 || hits[0].Added[0] != 0.9 || hits[0].Added[1] != 200 {
		t.Fatalf("entered with its values: %+v", hits)
	}
	gap := rd("h", 0.99, f(0.9), nil)
	if hits := tr.Step(r, at(3), []Reading{gap}); len(hits) != 1 {
		t.Fatalf("a gap leaves only after the duration: %v", hits)
	}
	hits := tr.Step(r, at(5), []Reading{gap})
	if len(hits) != 0 {
		t.Fatalf("still in after the duration of the gap: %v", hits)
	}
}

// The duration is that of the whole: a break of one condition starts the count again.
func TestTheDurationIsThatOfTheWholeSet(t *testing.T) {
	r := addedRule(t, 3*time.Minute)
	var tr Tracker
	ok := rd("h", 0.95, f(0.9), f(200))
	broken := rd("h", 0.95, f(0.1), f(200))
	tr.Step(r, at(0), []Reading{ok})
	tr.Step(r, at(2), []Reading{broken})
	if hits := tr.Step(r, at(3), []Reading{ok}); len(hits) != 0 {
		t.Fatalf("in after a break: %v", hits)
	}
	if hits := tr.Step(r, at(6), []Reading{ok}); len(hits) != 1 {
		t.Fatalf("not in after 3 minutes of holding: %v", hits)
	}
}

// A rule without and steps as before, the added values of a reading being ignored.
func TestARuleWithoutAndIgnoresAddedValues(t *testing.T) {
	r, _ := Compile(Spec{Name: "b", Metric: HostCPUBusy, Op: ">", Value: f(0.9)})
	var tr Tracker
	hits := tr.Step(r, at(0), []Reading{rd("h", 0.95, nil), rd("g", 0.5)})
	if len(hits) != 1 || hits[0].Object != "h" || len(hits[0].Added) != 0 {
		t.Fatalf("hits %+v", hits)
	}
}
