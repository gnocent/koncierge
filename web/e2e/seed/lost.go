package main

import (
	"context"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/sim"
	"koncierge/internal/store"
)

// Three captures of a small cluster, written in the history of the cluster `perdu` (v29, lot A1) before the server
// starts: the cluster is declared at a closed address, so that it is never read in this run, and its history holds what
// an earlier run read of it. The home screen says it unreachable, not never joined: it has data, the last one an hour and a
// half old (fleet.spec.ts).
func seedLost(ctx context.Context, data, cluster string, now time.Time) error {
	clk := clock.NewManual(now.Add(-3 * time.Hour))
	sc, err := sim.New("small", clk)
	if err != nil {
		return err
	}
	ret := config.Retention{Fine: 3 * time.Hour, Coarse: 72 * time.Hour, Aggregates: 15 * 24 * time.Hour, Topology: 15 * 24 * time.Hour}
	hist, err := store.OpenHistory(ctx, data, cluster, clk, ret)
	if err != nil {
		return err
	}
	defer hist.Close()
	for i := 0; i < 3; i++ {
		topo, err := sc.Topology(ctx)
		if err != nil {
			return err
		}
		if _, _, err := hist.Ingest(ctx, topo, store.CaptureOK, time.Second); err != nil {
			return err
		}
		clk.Advance(45 * time.Minute)
	}
	return nil
}
