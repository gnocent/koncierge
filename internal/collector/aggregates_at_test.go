package collector

import (
	"testing"
	"time"
)

// The slice of a past date says the date of the newest reading it holds: a list at that date shows that reading, not the minute asked.
func TestAggregatesAtSaysTheReadingItHolds(t *testing.T) {
	r := newRig(t)
	r.run(16)
	// only finished slices are read: the date is in the slice after the readings
	at := r.clk.Now().Add(time.Duration(StepAgg) * time.Second)
	a, err := r.coll.AggregatesAt(r.ctx, at.UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	if a.At <= 0 || a.At > at.UnixMilli() {
		t.Errorf("At %d for a date of %d", a.At, at.UnixMilli())
	}
}
