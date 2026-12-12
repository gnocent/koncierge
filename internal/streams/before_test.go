package streams

import "testing"

const day = 24 * hourMs

func ivs(spec ...int64) []Interval { // pairs (durationMs, count); count -1 = unknown
	var out []Interval
	t := int64(0)
	for i := 0; i < len(spec); i += 2 {
		c := int(spec[i+1])
		out = append(out, Interval{From: t, To: t + spec[i], Count: max(c, 0), Unknown: spec[i+1] < 0})
		t += spec[i]
	}
	return out
}

func TestBeforeDropDatedAndHeldFourDays(t *testing.T) {
	iv := ivs(10*day, 3, 4*day, 2)
	b := BeforeOf(iv, 14*day)
	if b.State != PresenceDropped || b.Count != 3 || b.DropFrom != 10*day || b.DropTo != 10*day || !b.Red {
		t.Fatalf("%+v", b)
	}
	// a drop under 7 days: red
	if b = BeforeOf(ivs(10*day, 3, 2*day, 2), 12*day); !b.Red {
		t.Fatalf("%+v", b)
	}
}

func TestBeforeAbsentStaysRedAndNeverZero(t *testing.T) {
	b := BeforeOf(ivs(5*day, 3, 3*day, 0), 100*day)
	if b.State != PresenceAbsent || !b.Red || b.Count != 3 {
		t.Fatalf("%+v", b)
	}
	// 0 for the whole history: red, no count of before
	b = BeforeOf(ivs(5*day, 0), 5*day)
	if b.State != PresenceAbsent || !b.Red || b.Count != 0 {
		t.Fatalf("%+v", b)
	}
}

func TestBeforeShortRunsAreNotHabit(t *testing.T) {
	// a rolling deployment 3 -> 2 -> 3 in minutes does not make a before
	b := BeforeOf(ivs(5*day, 3, 600_000, 2, 5*day, 3), 11*day)
	if b.State != PresenceStable || b.Count != 0 {
		t.Fatalf("%+v", b)
	}
}

func TestBeforeUnknownIntervalMakesNoHabitNoDate(t *testing.T) {
	// refused in the middle: the 3 held before is kept but the date of the drop is not given across the hole
	b := BeforeOf(ivs(5*day, 3, 2*day, -1, 2*day, 1), 9*day)
	if b.State != PresenceDropped || b.Count != 3 || b.DropFrom != 0 || b.DropTo != 0 {
		t.Fatalf("%+v", b)
	}
	// the last reading refused: unknown, never 0
	b = BeforeOf(ivs(5*day, 3, day, -1), 6*day)
	if b.State != PresenceUnknown || b.Now != 0 {
		t.Fatalf("%+v", b)
	}
	// unknown time alone does not make a habit
	if b = BeforeOf(ivs(5*day, -1, 2*day, 1), 7*day); b.Count != 0 {
		t.Fatalf("%+v", b)
	}
}

func TestBeforeUnknownUnderADayOfHistory(t *testing.T) {
	if b := BeforeOf(ivs(5*hourMs, 2), 5*hourMs); b.State != PresenceUnknown {
		t.Fatalf("%+v", b)
	}
}

func TestBeforeOlderDropIsNeutralButRemembered(t *testing.T) {
	b := BeforeOf(ivs(2*day, 3, 12*day, 2), 14*day)
	if b.State != PresenceDropped || b.Count != 3 || b.Red {
		t.Fatalf("%+v", b)
	}
}

func TestBeforeDropIsDatedOnTheLastPassageFromAbove(t *testing.T) {
	// 3 for 5 days, 2 for 2 minutes, 3 for 20 hours, 2 now: the drop is the last one, not the first
	iv := ivs(5*day, 3, 120_000, 2, 20*hourMs, 3, hourMs, 2)
	b := BeforeOf(iv, 6*day)
	at := 5*day + 120_000 + 20*hourMs
	if b.State != PresenceDropped || b.Count != 3 || b.DropFrom != at || b.DropTo != at {
		t.Fatalf("%+v", b)
	}
	// 3, then 4 for 2 hours (not held), then 2: the drop is dated where the count fell under 3
	b = BeforeOf(ivs(5*day, 3, 2*hourMs, 4, day, 2), 7*day)
	if b.Count != 3 || b.DropFrom != 5*day+2*hourMs {
		t.Fatalf("%+v", b)
	}
	// 3 for 10 days, 2 for 8 days, 3 for 3 hours, 2 now: the 3 hours are a surge, the loss is the one of 8 days ago, not forgotten, not red
	b = BeforeOf(ivs(10*day, 3, 8*day, 2, 3*hourMs, 3, hourMs, 2), 18*day+4*hourMs)
	if b.Red || b.State != PresenceDropped || b.Count != 3 || b.DropFrom != 10*day {
		t.Fatalf("%+v", b)
	}
}

// 3 for 5 days, 2 for 8 days, 3 for 10 minutes (a surge), then 2: the loss of 8 days ago is the one told, neutral past 7 days.
func TestBeforeAHeldLowerCountDoesNotForgetTheLossBeforeIt(t *testing.T) {
	iv := ivs(5*day, 3, 8*day, 2, 10*60_000, 3, 2*day, 2)
	b := BeforeOf(iv, 15*day+10*60_000)
	if b.State != PresenceDropped || b.Count != 3 || b.DropFrom != 5*day || b.Red {
		t.Fatalf("%+v", b)
	}
}

// 3 for 5 days, 2 for 30 hours, 3 for 10 minutes, then 2: the loss, 30 hours old, is dated on the passage before the surge.
func TestBeforeASurgeAfterAHeldLowerCountIsNotTheDrop(t *testing.T) {
	b := BeforeOf(ivs(5*day, 3, 30*hourMs, 2, 10*60_000, 3, hourMs, 2), 6*day+31*hourMs)
	if b.State != PresenceDropped || b.Count != 3 || b.DropFrom != 5*day || b.DropTo != 5*day {
		t.Fatalf("%+v", b)
	}
}

// An unknown count says why: nothing read, a last reading refused, under a day of history.
func TestBeforeUnknownSaysWhy(t *testing.T) {
	for _, c := range []struct {
		name string
		iv   []Interval
		want string
	}{
		{"no reading", nil, WhyUnknown},
		{"last reading refused", ivs(10*day, 3, day, -1), WhyUnreadable},
		{"under a day", ivs(day/2, 3), WhyShortHistory},
		{"long and stable", ivs(10*day, 3), ""},
	} {
		if b := BeforeOf(c.iv, 11*day); b.Why != c.want {
			t.Errorf("%s: why %q, want %q (%+v)", c.name, b.Why, c.want, b)
		}
	}
}
