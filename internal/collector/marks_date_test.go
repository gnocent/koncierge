package collector

import "testing"

// The age of a message between two marks is the one of InterpolatedDate: the series of the ends of the lag grid reads the same function.
func TestMarksAgeIsTheInterpolatedDate(t *testing.T) {
	m := marks{{end: 100, first: 1000, last: 1000}, {end: 300, first: 1400, last: 1400}}
	for _, offset := range []int64{100, 150, 299} {
		want := max(2000-InterpolatedDate(1000, 100, 1400, 300, offset), 1)
		if got := m.age(offset, 2000); got != want {
			t.Errorf("offset %d: %d, want %d", offset, got, want)
		}
	}
	if got := InterpolatedDate(1000, 100, 1400, 300, 200); got != 1200 {
		t.Errorf("middle: %d", got)
	}
}
