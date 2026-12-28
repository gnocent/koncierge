package replay

import (
	"math"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/store"
)

// At a low rate the lots are further apart than the minute of the window: the speed is told all the same, and it does
// not sag between two lots that are on time.
func TestTheRateOfASlowReplay(t *testing.T) {
	for _, rate := range []int{1, 5} {
		src := &log{records: messages(1000)}
		f := start(t, src, store.ReplayItem{From: 0, Until: 1000, Messages: 1000}, store.ReplaySpec{Rate: rate}, nil)
		clk := f.runner.clk.(*clock.Manual)
		every := time.Duration(minLot/rate) * time.Second
		for i := range 5 {
			if i > 0 {
				clk.Advance(every)
			}
			if _, err := f.step(); err != nil {
				t.Fatal(err)
			}
		}
		for _, later := range []time.Duration{0, every - time.Second} {
			clk.Advance(later)
			if got, ok := f.runner.Rate(f.job); !ok || math.Abs(got-float64(rate)) > 0.01 {
				t.Errorf("%d msg/s, %s after a lot: %v %v", rate, later, got, ok)
			}
		}
		// The next lot is late: the speed goes down.
		clk.Advance(every)
		if got, ok := f.runner.Rate(f.job); ok && got >= float64(rate) {
			t.Errorf("%d msg/s with a lot that is late: %v", rate, got)
		}
	}
}
