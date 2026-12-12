package clusters

import (
	"testing"
	"time"

	"koncierge/internal/sim"
)

// The cost of the corridor of a group of 100 topics when the buffers of the series hold every partition of a cluster of
// 100,000 (the preset scale-25000, one reading: the starts, the ends and the positions are in the buffers, none in the
// store). A measure, not a check: it logs the figures (run it with -v, under nice) and fails only far above them, since
// the workstation is slow and shared.
func TestRetentionCostOfAGroupOf100TopicsAt100kPartitions(t *testing.T) {
	if testing.Short() {
		t.Skip("100,000 partitions")
	}
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: scale-25000\n")
	c := r.c
	c.coll.CollectTopology(r.ctx)
	c.coll.CollectOffsets(r.ctx)
	topo := c.coll.Latest().Topology
	var names []string
	for _, tp := range topo.Topics {
		if len(names) < 100 && len(tp.Partitions) > 0 && !tp.Internal {
			names = append(names, tp.Name)
		}
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "big", Topics: names, Behaviour: sim.Stopped, Lag: 10}); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(61 * time.Second) // the next minute: the coarse series take the reading, the positions of the group too
	c.coll.CollectTopology(r.ctx)
	c.coll.CollectOffsets(r.ctx)
	snap := c.coll.Latest()
	to := snap.Topology.At / 1000
	var best, worst time.Duration
	var res *retentionResult
	for i := range 5 {
		begin := time.Now()
		var err error
		if res, err = c.retentionOf(r.ctx, snap.Topology, "big", to, false); err != nil {
			t.Fatal(err)
		}
		d := time.Since(begin)
		if i == 0 || d < best {
			best = d
		}
		worst = max(worst, d)
	}
	t.Logf("a group of %d topics, %d partitions, among %d in the buffers: best %s, worst %s of 5", len(res.Topics), len(res.Items), 100_000, best.Round(time.Millisecond), worst.Round(time.Millisecond))
	if len(res.Items) < 4*len(names) || worst > 60*time.Second {
		t.Errorf("%d partitions, %s", len(res.Items), worst)
	}
}
