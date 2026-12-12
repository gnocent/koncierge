package clusters

import (
	"testing"

	"koncierge/internal/series"
)

// A block read for a past date holds points after it: the total at that date is the last point of the hour before it, not the size of today.
func TestLastWithinIgnoresThePointsAfterTheDate(t *testing.T) {
	b := series.Block{Start: 1000, Step: 60, Vals: []int64{10, 20, 30, 999}} // slots at 1000, 1060, 1120, 1180
	if got := lastWithin(b, 1000-3600, 1120); got != 30 {
		t.Errorf("last at 1120: %d", got)
	}
	if got := lastWithin(b, 1000-3600, 1100); got != 20 {
		t.Errorf("last at 1100: %d", got)
	}
	if got := lastWithin(b, 1150, 1200); got != 999 {
		t.Errorf("a point inside: %d", got)
	}
	if got := lastWithin(b, 5000, 6000); got != series.Missing {
		t.Errorf("no point in the window: %d", got)
	}
}
