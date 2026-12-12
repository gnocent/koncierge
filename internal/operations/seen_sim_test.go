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

// playSeen plays the preset rolling (rebalance off) under a manual clock, a capture every 10 s, with the follow-up of the restarts
// and, if declared, the operation of the six machines beside it.
func playSeen(t *testing.T, declared bool) []store.SeenRestart {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewManual(time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC))
	spec, err := sim.Preset("rolling")
	if err != nil {
		t.Fatal(err)
	}
	for i := range spec.Script { // two minutes of captures before the script begins: a state before exists
		spec.Script[i].After += 2 * time.Minute
	}
	c := sim.NewSpec(spec, clk)
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	known := map[int32]source.Broker{}
	var in diag.Input
	input := func(context.Context) (diag.Input, bool) { return in, in.Topology != nil }
	look := func() {
		topo, err := c.Topology(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range topo.Brokers {
			known[b.ID] = b
		}
		in = diag.Input{Topology: topo, Known: known}
	}
	look()
	r := New(Deps{Cluster: "c", Store: st, Clock: clk, EveryMs: 30_000, Input: input})
	w := NewWatcher(WatchDeps{Cluster: "c", Store: st, Clock: clk, Input: input, Interval: func() int64 { return 10_000 },
		Journal: func(context.Context, int64) ([]SeenJournal, bool, error) { return nil, true, nil }})
	if declared {
		var all []int32
		for id := int32(1); id <= 12; id++ {
			all = append(all, id)
		}
		scope, _ := json.Marshal(Scope{Brokers: all})
		defs := Units(in, "machine", all)
		var ids []string
		for _, d := range defs {
			ids = append(ids, d.ID)
		}
		now := clk.Now().UnixMilli()
		if _, err := st.AddOperation(ctx, store.Operation{Cluster: "c", Kind: store.OperationRollingRestart, Scope: scope, Unit: "machine", Parallel: 1, Start: now, End: now + 3*3600_000, Author: "a"}, ids); err != nil {
			t.Fatal(err)
		}
	}
	for range 412 { // 12 x 10 s before the script; then 400 x 10 s: the six restarts take about 16 minutes
		clk.Advance(10 * time.Second)
		look()
		if err := r.Step(ctx); err != nil {
			t.Fatal(err)
		}
		if err := w.Once(ctx); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := st.SeenRestarts(ctx, "c", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// Six machines restarted one after the other with nobody declaring it: one group, one state before, and the leaders alone are said
// worse (the automatic rebalance is off), no point of a broker accused of what its neighbour did.
func TestSeenSimRollingNotDeclared(t *testing.T) {
	rows := playSeen(t, false)
	groups := GroupSeen(rows)
	for _, r := range rows {
		t.Logf("%d %d-%d %s %s", r.Broker, r.Down, r.Back, r.State, r.Checks)
	}
	must(t, len(groups) == 1 && len(groups[0]) == 12, "%d groups, %d rows", len(groups), len(rows))
	worse := 0
	for _, r := range rows {
		must(t, SeenConcluded(r.State) && r.Back > 0, "%+v", r)
		var c Checks
		must(t, json.Unmarshal(r.Checks, &c) == nil, "%s", r.Checks)
		for _, p := range c.Points {
			must(t, p.Name == PointLeaders || p.Verdict == VerdictSame || p.Verdict == VerdictNotWorse, "broker %d: %+v", r.Broker, p)
		}
		if r.State == SeenWorse {
			worse++
		}
	}
	must(t, worse > 0, "no broker said worse on its leaders: %+v", rows)
}

// The same scenario declared: the operation follows the brokers, the follow-up of the restarts keeps no group.
func TestSeenSimRollingDeclared(t *testing.T) {
	rows := playSeen(t, true)
	must(t, len(rows) == 0, "%+v", rows)
}
