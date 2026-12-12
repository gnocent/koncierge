package operations

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/diag"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// playRolling plays the preset rolling under a manual clock, a capture every 10 s, with an operation declared by machine.
// It gives the units at the end and the kinds of advice seen.
func playRolling(t *testing.T, tweak func(c *sim.Cluster)) ([]store.OperationUnit, map[string]bool) {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewManual(time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC))
	c, err := sim.New("rolling", clk)
	if err != nil {
		t.Fatal(err)
	}
	if tweak != nil {
		tweak(c)
	}
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	known := map[int32]source.Broker{}
	var in diag.Input
	input := func(context.Context) (diag.Input, bool) { return in, in.Topology != nil }
	r := New(Deps{Cluster: "c", Store: st, Clock: clk, EveryMs: 30_000, Input: input})
	var all []int32
	for id := int32(1); id <= 12; id++ {
		all = append(all, id)
	}
	scope, _ := json.Marshal(Scope{Brokers: all})
	topo, _ := c.Topology(ctx)
	for _, b := range topo.Brokers {
		known[b.ID] = b
	}
	in = diag.Input{Topology: topo, Known: known}
	defs := Units(in, "machine", all)
	var ids []string
	for _, d := range defs {
		ids = append(ids, d.ID)
	}
	if len(defs) != 6 {
		t.Fatalf("units: %+v", defs)
	}
	now := clk.Now().UnixMilli()
	id, err := st.AddOperation(ctx, store.Operation{Cluster: "c", Kind: store.OperationRollingRestart, Scope: scope, Unit: "machine", Parallel: 1, Start: now, End: now + 3*3600_000, Author: "a"}, ids)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]bool{}
	for range 400 { // 400 x 10 s: the six restarts take about 16 minutes
		clk.Advance(10 * time.Second)
		topo, err := c.Topology(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range topo.Brokers {
			known[b.ID] = b
		}
		in = diag.Input{Topology: topo, Known: known}
		if err := r.Step(ctx); err != nil {
			t.Fatal(err)
		}
		if s, ok := r.Current(); ok {
			kinds[s.Advice.Kind] = true
		}
	}
	us, _ := st.OperationUnits(ctx, id)
	return us, kinds
}

// The six machines go down, catch up and are checked; the advice says to wait, then that the next can go.
func TestRunnerFollowsRollingRestart(t *testing.T) {
	us, kinds := playRolling(t, nil)
	for _, u := range us {
		must(t, u.State == store.UnitChecked && u.Restarts == 1 && !u.Deduced && !u.Overlap && !u.Early, "%+v", u)
	}
	must(t, kinds[AdviceWaitISR] && kinds[AdviceGo] && !kinds[AdviceOver], "%v", kinds)
}

// The same scenario with the rebalance turned on: the leaders are awaited, and the preset's election never comes (the
// simulator does not rebalance): the units are checked once the wait of an interval and a margin passed.
func TestRunnerRollingWithRebalanceOn(t *testing.T) {
	us, kinds := playRolling(t, func(c *sim.Cluster) {
		for id := int32(1); id <= 12; id++ {
			_ = c.SetBrokerConfig(id, KeyAutoRebalance, "true")
			_ = c.SetBrokerConfig(id, KeyRebalanceCheck, "30")
		}
	})
	must(t, kinds[AdviceWaitLeaders], "%v", kinds)
	checked := 0
	for _, u := range us {
		if u.State == store.UnitChecked {
			checked++
		}
	}
	must(t, checked >= 1, "%+v", us)
}
