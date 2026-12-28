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
	stopped := r.clk.Now().UnixMilli()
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
	r.c.preferredAt.keep(nil, 0, nil)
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
	if is == nil || is.Severity != diag.Info || is.Counts.Partitions == 0 {
		t.Fatalf("at eleven minutes: %+v", is)
	}
	// It dates from the stop that moved the leaders, not from the ten minutes that it waited to be said.
	if is.Since < stopped || is.Since > stopped+time.Minute.Milliseconds() {
		t.Errorf("since %d, the broker stopped at %d", is.Since, stopped)
	}
	// it shows in the memo as a low problem, counted
	if m := r.c.fleetNow(); m.Counts.Info == 0 {
		t.Errorf("counts: %+v", m.Counts)
	}
}

// Each partition has its own date: from its event when the history holds it, else from the first sight; a partition that is back
// in place is forgotten; a Koncierge that restarts finds the dates again in the events.
func TestPreferredDatesAreByPartition(t *testing.T) {
	const hour = int64(3600_000)
	var d preferredDates
	now := 10 * hour
	ev := map[string]int64{"t/0": 8 * hour, "t/1": 9 * hour} // two brokers restarted an hour apart
	got := d.keep([]string{"t/0", "t/1", "t/2"}, now, func([]string) map[string]int64 { return ev })
	if got["t/0"] != (awaySpan{8 * hour, now}) || got["t/1"] != (awaySpan{9 * hour, now}) || got["t/2"] != (awaySpan{now, now}) {
		t.Fatalf("dates: %v", got)
	}
	var restarted preferredDates // a restart of Koncierge: no memory, the events say it all
	if got := restarted.keep([]string{"t/0", "t/1"}, now+hour, func([]string) map[string]int64 { return ev }); got["t/0"].since != 8*hour {
		t.Fatalf("after a restart: %v", got)
	}
	d.keep([]string{"t/1"}, now, func([]string) map[string]int64 { t.Fatal("asked again for a known partition"); return nil })
	if _, ok := d.at["t/0"]; ok {
		t.Error("a partition back in place was not forgotten")
	}
}

// Nothing to say: the dates are forgotten.
func TestPreferredCountRestarts(t *testing.T) {
	r := newRig(t)
	r.run(2)
	c := r.c
	c.preferredAt.keep([]string{"t/0"}, r.clk.Now().UnixMilli()-11*60*1000, nil)
	if got := c.preferredIssue(r.ctx, diag.Input{}); got != nil {
		t.Fatalf("nothing to say: %+v", got)
	}
	if len(c.preferredAt.at) != 0 {
		t.Error("the dates were not forgotten")
	}
}
