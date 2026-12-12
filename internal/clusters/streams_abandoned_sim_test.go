package clusters

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/sim"
	"koncierge/internal/streams"
)

// The rule of the abandoned repartition judges what the simulator renders after a change of topology: no partition
// dealt, the group Stable, the position still.
func TestStreamsLivesJudgesTheAbandonedRepartitionOfTheSimulator(t *testing.T) {
	old := "app33-KSTREAM-AGGREGATE-0000000004-repartition"
	spec := sim.Spec{Seed: 1,
		Topics: []sim.TopicSpec{
			{Name: "__consumer_offsets", Partitions: 50, RF: 3, Compact: true, Internal: true},
			{Name: "orders", Partitions: 6, RF: 3, RateMsgsPerSec: 10},
			{Name: old, Partitions: 3, RF: 3, RateMsgsPerSec: 6}},
		Groups: []sim.GroupSpec{{Name: "app33", Protocol: "stream", Members: 2, Threads: 1, Behaviour: sim.Lagging, Lag: 10, Topics: []string{"orders", old}}}}
	t0 := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	clk := clock.NewManual(t0)
	c := sim.NewSpec(spec, clk)
	clk.Advance(time.Hour)
	changeAt := clk.Now()
	if err := c.ChangeTopology("app33", []string{old}, nil, nil); err != nil {
		t.Fatal(err)
	}
	clk.Advance(2 * time.Hour)
	ctx := context.Background()
	topo, err := c.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	g := topo.Group("app33")
	var members []streams.Member
	for _, m := range g.Members {
		members = append(members, streams.Member{ID: m.ID, ClientID: m.ClientID, Host: m.ClientHost, Assigned: m.Assigned})
	}
	// the position over the period: what the sampler records, still, on two samples
	a, _ := c.Offsets(ctx, nil, []string{"app33"})
	clk.Advance(time.Hour)
	b, _ := c.Offsets(ctx, nil, []string{"app33"})
	still := true
	for p, v := range a.Commits["app33"][old] {
		still = still && b.Commits["app33"][old][p] == v
	}
	if len(a.Commits["app33"][old]) != 3 || !still {
		t.Fatalf("the positions of the old repartition: %v then %v", a.Commits["app33"][old], b.Commits["app33"][old])
	}
	app := streams.Application{Name: "app33", State: g.State, Repartitions: []streams.Repartition{{Topic: old}}}
	now := clk.Now().UnixMilli()
	in := streamsLivesIn{Apps: []streams.Application{app}, Now: now,
		Hist: streamsHistory{Read: true,
			Events:   map[string][]streams.TopicEvent{"app33": {{Topic: "app33-new-repartition", Created: true, Hi: changeAt.UnixMilli(), ID: "N"}}},
			Appeared: map[string]int64{old: t0.UnixMilli()}},
		Facts:  streamsFacts{Members: map[string][]streams.Member{"app33": members}, Unread: map[string]bool{}, Undescribed: map[string]bool{}},
		Frozen: map[string]bool{old: still}}
	if got := streamsLivesFrom(in)[old].Status; got != streams.StatusAbandoned {
		t.Fatalf("status %v for %s, state %q, members %+v", got, old, g.State, members)
	}
	in.Frozen[old] = false
	if got := streamsLivesFrom(in)[old].Status; got == streams.StatusAbandoned {
		t.Fatal("a position that moves is not abandoned")
	}
}
