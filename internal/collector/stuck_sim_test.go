package collector

import (
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/sim"
)

// A group of the simulator whose members stay and keep committing the same offset, while the
// production goes on, is stuck for the diagnosis once the window of its advances has passed, and not
// before; it leaves growing_lag for it. Running again, the problem ends.
func TestAStuckGroupIsRaisedThenResolvedFromTheSimulator(t *testing.T) {
	r := newRig(t)
	spec, err := sim.Preset("small")
	if err != nil {
		t.Fatal(err)
	}
	spec.Groups = append(spec.Groups, sim.GroupSpec{Name: "wedged", Topics: []string{"clickstream"}, Members: 3})
	r.sim = sim.NewSpec(spec, r.clk)
	r.coll = New(r.cfg, r.sim, r.hist, Options{Clock: r.clk, OffsetStream: r.sim.OffsetStream()})
	issues := func() map[string][]string {
		a := r.coll.Live()
		in := diag.Input{Topology: r.coll.Latest().Topology, Lags: a.Lags, Manual: a.Manual, Activity: a.Activity}
		out := map[string][]string{}
		for _, iss := range diag.Issues(in) {
			for _, it := range iss.Items {
				out[iss.Kind] = append(out[iss.Kind], it.Name)
			}
		}
		return out
	}
	has := func(kind string) bool {
		for _, name := range issues()[kind] {
			if name == "wedged" {
				return true
			}
		}
		return false
	}

	r.run(8) // two minutes of a group that runs
	if has(diag.KindGroupStuck) || has(diag.KindGrowingLag) {
		t.Fatalf("a group that runs: %v", issues())
	}
	if err := r.sim.SetGroupBehaviour("wedged", sim.Stuck); err != nil {
		t.Fatal(err)
	}
	r.run(8) // two minutes: its lag grows, its last advance is within the window of 5 minutes
	if has(diag.KindGroupStuck) {
		t.Errorf("stuck before the window has passed: %v", issues())
	}
	r.run(20) // seven minutes in all
	if !has(diag.KindGroupStuck) || has(diag.KindGrowingLag) {
		t.Fatalf("stuck group: %v", issues())
	}
	var item diag.Item
	for _, iss := range diag.Issues(diag.Input{Topology: r.coll.Latest().Topology, Lags: r.coll.Live().Lags, Activity: r.coll.Live().Activity}) {
		if iss.Kind == diag.KindGroupStuck {
			item = iss.Items[0]
		}
	}
	if item.Name != "wedged" || item.Stalled != 12 || item.Of != 12 || item.Since == 0 || item.Value == 0 {
		t.Errorf("object: %+v", item)
	}
	if since := r.clk.Now().UnixMilli() - item.Since; since < int64(5*time.Minute/time.Millisecond) {
		t.Errorf("stuck since %d ms", since)
	}

	if err := r.sim.SetGroupBehaviour("wedged", sim.CaughtUp); err != nil {
		t.Fatal(err)
	}
	r.run(4)
	if has(diag.KindGroupStuck) {
		t.Errorf("still stuck a minute after it runs again: %v", issues())
	}
}
