package collector

import "testing"

func TestAgeWithoutAMarkIsZero(t *testing.T) {
	var m marks
	if got := m.age(10, 1_000_000); got != 0 {
		t.Errorf("no mark: %d", got)
	}
}

func TestAgeOfAGroupUpToDateIsZero(t *testing.T) {
	m := marks{}.observe(100, 1000, 1000).observe(200, 2000, 2000)
	for _, offset := range []int64{200, 250} {
		if got := m.age(offset, 9000); got != 0 {
			t.Errorf("position %d: %d", offset, got)
		}
	}
}

// Before the first mark, only a minimum is known: the age of that mark.
func TestAgeBeforeTheFirstMarkIsAMinimum(t *testing.T) {
	m := marks{}.observe(100, 1_000_000, 1_000_000)
	if got := m.age(50, 2_000_000); got != 1_000_000 {
		t.Errorf("older than all: %d", got)
	}
}

func TestAgeIsInterpolatedBetweenTwoMarks(t *testing.T) {
	m := marks{{end: 100, first: 990_000, last: 1_000_000}, {end: 200, first: 1_100_000, last: 1_100_000}}
	if got := m.age(150, 2_000_000); got != 950_000 {
		t.Errorf("age: %d", got)
	}
	// A message that is late is never dated 0, which says that it is not estimated.
	if got := m.age(199, 1_000_000); got != 1 {
		t.Errorf("late: %d", got)
	}
}

// On a steady production read every 15 s, the estimate is within a reading of the true age, and within the bounds.
func TestAgeIsWithinAReadingOfTheTruth(t *testing.T) {
	const step = 15_000
	const rate = 10 // messages a second
	var m marks
	var now int64
	for now = 0; now <= 3_600_000; now += step {
		m = m.observe(now/1000*rate, now, now)
	}
	now -= step
	for offset := int64(5); offset < now/1000*rate; offset += 997 {
		truth := now - offset*1000/rate
		got := m.age(offset, now)
		if got < truth-step || got > truth+step {
			t.Errorf("offset %d: age %d, true %d", offset, got, truth)
		}
		if lo, hi, open := m.behind(offset, now, now); !open && (got < lo || got > hi) {
			t.Errorf("offset %d: age %d outside [%d, %d]", offset, got, lo, hi)
		}
	}
}

// Two readings of the same end make one mark: no interval of no message to divide by.
func TestAgeAfterTwoReadingsOfTheSameEnd(t *testing.T) {
	m := marks{}.observe(100, 0, 0).observe(100, 15_000, 15_000).observe(200, 30_000, 30_000).observe(200, 45_000, 45_000)
	// Offset 100 appeared after 15 s and before 30 s: at 15 s by interpolation.
	if got := m.age(100, 75_000); got != 60_000 {
		t.Errorf("age: %d", got)
	}
}
