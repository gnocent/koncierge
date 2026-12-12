package collector

import (
	"testing"
	"time"

	"koncierge/internal/sim"
)

// The date from which a group is "stopped for N days" is the later of its first sight and its last advance. It
// outlives a restart of Koncierge (a group that was dead before the restart is not new), and a group that advances
// keeps it recent.
func TestTheDateOfLastActivityOfAGroupOutlivesARestart(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "slow", Topics: []string{"clickstream"}, Behaviour: sim.Growing, RateMsgsPerSec: 30}); err != nil {
		t.Fatal(err)
	}
	r.run(6)
	first := r.clk.Now().UnixMilli()
	activeAt := func() map[string]int64 {
		out := map[string]int64{}
		for name, a := range r.coll.Live().Activity {
			out[name] = a.ActiveAt
		}
		return out
	}
	seen := activeAt()
	if seen["analytics"] == 0 || seen["analytics"] > first || first-seen["analytics"] > 2*60_000 {
		t.Fatalf("a stopped group is dated at its first sight: %v (now %d)", seen, first)
	}
	r.clk.Advance(4 * 24 * time.Hour) // the stopped group stays where it is; slow and clickstream-agg go on
	r.run(6)
	now := r.clk.Now().UnixMilli()
	got := activeAt()
	if got["analytics"] != seen["analytics"] {
		t.Errorf("a group that does not move keeps its date: %d, was %d", got["analytics"], seen["analytics"])
	}
	if now-got["slow"] > 2*60_000 {
		t.Errorf("a group that advances is dated at its last advance: %d, now %d", got["slow"], now)
	}

	// A restart: the buffers are written, a new collector reads the history again.
	r.coll.flush(r.ctx)
	r.hist.Close()
	r.open()
	r.run(6)
	again := activeAt()
	if again["analytics"] != seen["analytics"] {
		t.Errorf("after a restart the stopped group keeps its date: %d, was %d", again["analytics"], seen["analytics"])
	}
	if again["clickstream-agg"] == 0 || r.clk.Now().UnixMilli()-again["clickstream-agg"] > 4*60_000 {
		t.Errorf("after a restart a group that is read is recent: %d", again["clickstream-agg"])
	}
}
