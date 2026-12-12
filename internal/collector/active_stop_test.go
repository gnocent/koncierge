package collector

import (
	"testing"
	"time"

	"koncierge/internal/sim"
)

// Only the days that Koncierge observed count towards "stopped for N days": a stop of Koncierge is not a day of the
// group, whoever read during it.
func TestAStopOfKonciergeDoesNotAgeTheGroups(t *testing.T) {
	const day = 24 * time.Hour
	limit := (3 * day).Milliseconds() // alerts.abandoned_days = 3
	r := newRig(t)
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "slow", Topics: []string{"clickstream"}, Behaviour: sim.Growing, RateMsgsPerSec: 30}); err != nil {
		t.Fatal(err)
	}
	age := func(group string) int64 {
		r.coll.bufMu.RLock()
		defer r.coll.bufMu.RUnlock()
		at, ok := r.coll.activeAt[group]
		if !ok {
			t.Fatalf("no date for %q: %v", group, r.coll.activeAt)
		}
		return r.clk.Now().UnixMilli() - at
	}
	r.run(6)
	r.clk.Advance(2 * day) // two days observed: "analytics" does not move, "slow" does
	r.run(6)
	if got := age("analytics"); got > limit {
		t.Fatalf("two observed days: the stopped group is %d ms old, over the limit %d", got, limit)
	}

	// Koncierge stops for four days; the groups go on reading meanwhile.
	r.coll.flush(r.ctx)
	r.hist.Close()
	r.clk.Advance(4 * day)
	r.open()
	if got := age("slow"); got > limit {
		t.Errorf("a group seen active the day before the stop is %d ms old at the restart, over the limit %d", got, limit)
	}
	if got := age("analytics"); got > limit {
		t.Errorf("a group stopped for two observed days is %d ms old at the restart, over the limit %d: the stop counted", got, limit)
	}

	r.clk.Advance(day) // one more day observed: three for the stopped group
	r.run(6)
	if got := age("analytics"); got <= limit {
		t.Errorf("a group stopped for three observed days is %d ms old, not over the limit %d", got, limit)
	}
	if got := age("slow"); got > limit {
		t.Errorf("a group that advances is %d ms old, over the limit %d", got, limit)
	}
}
