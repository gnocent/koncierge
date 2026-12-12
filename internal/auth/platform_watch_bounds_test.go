package auth

import (
	"fmt"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// The memory of the refusals is bounded whatever the names a client sends: per access, and a name
// that could not be kept still counts for the episode.
func TestTheMemoryOfTheRefusalsIsBounded(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 11, 21, 10, 0, 0, 0, time.UTC))
	w := newPlatformWatch(clk)
	started := 0
	for i := 0; i < 5*maxRefusedPerAccess; i++ {
		if _, s := w.refused("agent", fmt.Sprintf("p%d", i)); s {
			started++
		}
		clk.Advance(time.Millisecond)
	}
	if n := len(w.accesses["agent"].people); n > maxRefusedPerAccess {
		t.Errorf("%d people kept, at most %d", n, maxRefusedPerAccess)
	}
	if started != 1 {
		t.Errorf("%d episodes started, wanted 1", started)
	}
	if !w.enumerating("agent") {
		t.Error("no episode")
	}
	// Once old, everything goes.
	clk.Advance(platformEnumerationWindow + platformBrakeMax)
	w.refused("agent", "last")
	if n := len(w.accesses["agent"].people); n != 1 {
		t.Errorf("%d people kept after the window, wanted 1", n)
	}
	if w.enumerating("agent") {
		t.Error("an episode that is over")
	}
}
