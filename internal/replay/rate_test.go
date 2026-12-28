package replay

import (
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/store"
)

// The speed of a job comes from the lots of the last minute: none is told on the first lot, after a resume, or once
// nothing has been produced for the whole window.
func TestTheRateOfAReplay(t *testing.T) {
	src := &log{records: messages(9000)}
	f := start(t, src, store.ReplayItem{From: 0, Until: 9000, Messages: 9000}, store.ReplaySpec{}, nil)
	clk := f.runner.clk.(*clock.Manual)
	lot := func(after time.Duration) {
		t.Helper()
		clk.Advance(after)
		if _, err := f.step(); err != nil {
			t.Fatal(err)
		}
	}
	none := func(when string) {
		t.Helper()
		if rate, ok := f.runner.Rate(f.job); ok {
			t.Errorf("%s: a rate of %v", when, rate)
		}
	}
	none("before the first lot")
	lot(0)
	none("first lot")
	lot(10 * time.Second)
	if rate, ok := f.runner.Rate(f.job); !ok || rate != 200 {
		t.Errorf("two lots of 2000 ten seconds apart: %v %v", rate, ok)
	}
	clk.Advance(2 * time.Minute)
	none("nothing for two minutes")

	lot(0)
	lot(10 * time.Second)
	if err := f.runner.Pause(t.Context(), "someone", f.job); err != nil {
		t.Fatal(err)
	}
	if err := f.runner.Resume(t.Context(), "someone", f.job); err != nil {
		t.Fatal(err)
	}
	none("after a resume")
}
