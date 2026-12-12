package clusters

import (
	"slices"
	"testing"
	"time"

	"koncierge/internal/diag"
)

func preferredOf(items []diag.Issue) *diag.Issue {
	i := slices.IndexFunc(items, func(is diag.Issue) bool { return is.Kind == diag.KindLeadersNotPreferred })
	if i < 0 {
		return nil
	}
	return &items[i]
}

// The leaders away from their preferred replica are a problem after ten minutes of gap, no sooner; a gap that closes
// starts the count again; and the problem is low.
func TestLeadersNotPreferredAfterTenMinutes(t *testing.T) {
	r := newRig(t)
	r.run(2)
	topo := r.c.coll.Latest().Topology
	// a broker that restarts: its leaders went elsewhere and do not come back by themselves
	id := topo.Brokers[0].ID
	if err := r.sim.BrokerDown(id); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	if err := r.sim.BrokerUp(id); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(2 * time.Minute)
	r.run(4)
	in, err := r.c.input(r.ctx, &view{Live: true, At: r.c.coll.Latest().Topology.At, Topology: r.c.coll.Latest().Topology, Snapshot: r.c.coll.Latest()})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := diag.PreferredIssue(in); !ok {
		t.Skip("the simulator brings the leaders back by itself")
	}
	r.c.preferredSince.Store(0)
	issues := func() []diag.Issue {
		got, _, err := r.c.liveIssues(r.ctx)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if preferredOf(issues()) != nil {
		t.Fatal("said at the first sight")
	}
	r.clk.Advance(9 * time.Minute)
	if preferredOf(issues()) != nil {
		t.Fatal("said at nine minutes")
	}
	r.clk.Advance(2 * time.Minute)
	is := preferredOf(issues())
	if is == nil || is.Severity != diag.Info || is.Since != r.c.preferredSince.Load() || is.Counts.Partitions == 0 {
		t.Fatalf("at eleven minutes: %+v", is)
	}
	// it shows in the memo as a low problem, counted
	if m := r.c.fleetNow(); m.Counts.Info == 0 {
		t.Errorf("counts: %+v", m.Counts)
	}
}

// The count starts at the first sight and holds across the passes; a gap that is not seen resets it.
func TestPreferredCountRestarts(t *testing.T) {
	r := newRig(t)
	r.run(2)
	c := r.c
	c.preferredSince.Store(r.clk.Now().UnixMilli() - 11*60*1000)
	if got := c.preferredIssue(diag.Input{}); got != nil {
		t.Fatalf("nothing to say: %+v", got)
	}
	if c.preferredSince.Load() != 0 {
		t.Error("the count was not forgotten")
	}
}
