package assistant

import "testing"

// A steady counter read in a slice that is not over (40 s old) gives no point for it: dividing its rise by 300 s
// would draw a drop of 87 % and a gap against yesterday that is not one.
func TestCounterRatesLeaveTheOpenSliceOut(t *testing.T) {
	pts := []seriesPoint{{0, 0}, {300, 3000}, {600, 6000}, {900, 7000}} // 10 /s; the last slice, started 40 s ago, holds 1000
	got := counterRates(pts, 940, 300)
	if len(got) != 2 || got[1].T != 600 || got[1].V != 10 {
		t.Fatalf("rates: %+v", got)
	}
	// Once the slice is over, it counts.
	if got = counterRates(pts, 1200, 300); len(got) != 3 {
		t.Fatalf("finished slice dropped: %+v", got)
	}
}

// A counter that went back (a restart) has no point there, not a zero.
func TestCounterRatesSkipACounterThatWentBack(t *testing.T) {
	got := counterRates([]seriesPoint{{0, 5000}, {300, 100}, {600, 3100}}, 2000, 300)
	if len(got) != 1 || got[0].T != 600 || got[0].V != 10 {
		t.Fatalf("rates: %+v", got)
	}
}
