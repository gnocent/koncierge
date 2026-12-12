package rules

import (
	"testing"
	"time"
)

// "Already crossing when first seen" holds for an object, not for a rule: an object that the tracker
// reads for the first time already over the threshold, at a reading that is not the first of its rule
// (its agent answered a cycle late after a restart), may have crossed before, so that its date is only
// the one it saw. An object that was read under the threshold and then crosses is dated exactly.
func TestAnObjectFirstSeenAlreadyCrossingBeganBefore(t *testing.T) {
	r := rule(t, "<", 0.3, 0)
	var late Tracker
	late.Step(r, at(0), read("a", 0.9)) // the first reading of the rule: b has not answered
	late.Step(r, at(1), read("a", 0.9, "b", 0.1))
	if n, since := late.Standing(r); n != 1 || since != at(1) || !late.StandingBefore(r) {
		t.Errorf("first seen crossing: %d %d %v", n, since, late.StandingBefore(r))
	}

	var watched Tracker
	watched.Step(r, at(0), read("a", 0.9, "b", 0.9))
	watched.Step(r, at(1), read("a", 0.9, "b", 0.1))
	if n, since := watched.Standing(r); n != 1 || since != at(1) || watched.StandingBefore(r) {
		t.Errorf("read under, then crossing: %d %d %v", n, since, watched.StandingBefore(r))
	}
}

// A tracker that takes over from another keeps, for the rules it is told to keep, the objects that are in,
// since when they hold, and the duration that has run: the next step goes on, it does not start again.
func TestCarryKeepsWhatTheOtherTrackerKnewOfTheRulesKept(t *testing.T) {
	r := rule(t, "<", 0.3, 2*time.Minute)
	var old Tracker
	old.Step(r, at(0), read("a", 0.1, "b", 0.9)) // a under, not yet in
	old.Step(r, at(1), read("a", 0.1, "b", 0.9))
	old.Step(r, at(3), read("a", 0.1, "b", 0.9)) // a in since the wait of 2 minutes
	if n, _ := old.Standing(r); n != 1 {
		t.Fatalf("setup: %d in", n)
	}
	_, sinceOld := old.Standing(r)

	var next Tracker
	next.Carry(&old, func(name string) bool { return name == "r" })
	if n, since := next.Standing(r); n != 1 || since != sinceOld {
		t.Errorf("after the carry: %d in since %d, before %d", n, since, sinceOld)
	}
	// The step that follows goes on: a stays in, it is not a first reading that starts again.
	if got := names(next.Step(r, at(4), read("a", 0.1, "b", 0.9))); got != "a" {
		t.Errorf("a stays in: %q", got)
	}
	// The old tracker is not changed by what the new one does.
	next.Step(r, at(5), read("a", 0.9, "b", 0.9))
	if n, _ := old.Standing(r); n != 1 {
		t.Error("the old tracker follows the new one")
	}

	// A rule that is not kept starts from nothing.
	var other Tracker
	other.Carry(&old, func(string) bool { return false })
	if n, _ := other.Standing(r); n != 0 || other.Size(r) != 0 {
		t.Errorf("a rule not kept: %d", n)
	}
}
