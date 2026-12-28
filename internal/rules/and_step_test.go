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

// A value that is absent for a condition is no crossing: the object does not enter, and one that is in stays in, not
// measured, with the last values that held: a reading that cannot be judged is no return under the threshold.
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
	if len(hits) != 1 || !hits[0].Unmeasured || hits[0].Value != 0.95 {
		t.Fatalf("a gap is not a return under the threshold: %v", hits)
	}
	under := rd("h", 0.5, f(0.9), f(200))
	tr.Step(r, at(6), []Reading{under})
	if hits := tr.Step(r, at(8), []Reading{under}); len(hits) != 0 {
		t.Fatalf("a judged value under the threshold leaves it: %v", hits)
	}
}

// A relative rule whose reference is not known cannot be judged: the object that is in stays in, not measured.
func TestAMissingReferenceIsNotAReturnUnderTheThreshold(t *testing.T) {
	r, err := Compile(Spec{Name: "drop", Metric: TopicProduced, Vs: "1d", Op: "<", Value: f(-50)})
	if err != nil {
		t.Fatal(err)
	}
	var tr Tracker
	tr.Step(r, at(0), []Reading{{Object: "t", Value: 1, Ref: f(100)}})
	hits := tr.Step(r, at(5), []Reading{{Object: "t", Value: 90}})
	if len(hits) != 1 || !hits[0].Unmeasured {
		t.Fatalf("%+v", hits)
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

// An added condition that no longer has a reason to be (the object is gone) closes the alert like the main one, though the
// reading cannot be judged.
func TestAnAddedConditionOfAnObjectThatIsGoneClosesTheAlert(t *testing.T) {
	r := addedRule(t, 0)
	var tr Tracker
	tr.StepExisting(r, at(0), []Reading{rd("h", 0.95, f(0.9), f(200))}, nil)
	gone := func(o string) bool { return o == "h" }
	if hits := tr.StepExisting(r, at(1), []Reading{rd("h", 0.95, nil, nil)}, gone); len(hits) != 0 {
		t.Errorf("%+v", hits)
	}
	var kept Tracker
	kept.StepExisting(r, at(0), []Reading{rd("h", 0.95, f(0.9), f(200))}, nil)
	if hits := kept.StepExisting(r, at(1), []Reading{rd("h", 0.95, nil, nil)}, func(string) bool { return false }); len(hits) != 1 || !hits[0].Unmeasured {
		t.Errorf("not gone: %+v", hits)
	}
}
