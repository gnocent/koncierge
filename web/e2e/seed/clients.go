package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/sim"
	"koncierge/internal/store"
)

// Ten days of readings of the clients of the groups of the simulated cluster `clients` (preset clients), one an hour, written as the server
// writes them: each reading of the simulator (the clock of the seed is a manual one, the script of the preset plays at its dates) goes to
// the follow of the clients (collector.ClientTracker), whose changes are written with the capture (group_clients_changed) and whose rows are
// written to marks.db (client_seen) as the due date of the marks does. No row is written by hand. The history ends now, in the state
// the preset has after its ninth day: two names new in checkout-api, two gone and a machine gone in report-builder, names that
// change in event-fanout, and a static holder of inventory-sync that has kept its partitions for three days.
const clientsEvery = time.Hour

func seedClients(ctx context.Context, data, cluster string, end time.Time) error {
	began := time.Now()
	end = end.UTC().Truncate(clientsEvery)
	start := end.Add(-10 * 24 * time.Hour)
	clk := clock.NewManual(start)
	ret := config.Retention{Fine: 3 * time.Hour, Coarse: 72 * time.Hour, Aggregates: 15 * 24 * time.Hour, Topology: 15 * 24 * time.Hour}
	hist, err := store.OpenHistory(ctx, data, cluster, clk, ret)
	if err != nil {
		return err
	}
	defer hist.Close()
	sc, err := sim.New("clients", clk)
	if err != nil {
		return err
	}
	tracker := collector.NewClientTracker(start.UnixMilli())
	var told int
	for at := start; !at.After(end); at = at.Add(clientsEvery) {
		clk.Set(at)
		topo, err := sc.Topology(ctx)
		if err != nil {
			return err
		}
		topo.At = at.UnixMilli()
		seen := make([]collector.GroupSeen, 0, len(topo.Groups))
		for i := range topo.Groups {
			g := &topo.Groups[i]
			gs := collector.GroupSeen{Name: g.Name, Read: !g.Undescribed && !topo.OffsetsLeaderLost(g.Name)}
			for _, m := range g.Members {
				gs.Members = append(gs.Members, collector.MemberSeen{ClientID: m.ClientID, Host: strings.TrimPrefix(m.ClientHost, "/")})
			}
			seen = append(seen, gs)
		}
		ex := &store.Exact{}
		for _, d := range tracker.Observe(topo.At, seen) {
			ex.ClientChanges = append(ex.ClientChanges, store.ClientChange{At: topo.At, LastReadMs: d.LastReadMs, Group: d.Group, New: d.New, Gone: d.Gone, NewTotal: d.NewTotal, GoneTotal: d.GoneTotal, GoneMinMs: d.GoneMinMs, GoneMaxMs: d.GoneMaxMs})
			told++
		}
		if _, _, err := hist.IngestWith(ctx, topo, store.CaptureOK, 100*time.Millisecond, ex); err != nil {
			return err
		}
		// The due date of the marks: the rows that changed, the instant of the write, what is forgotten.
		gone := tracker.Forget(topo.At)
		rows := append(tracker.Dirty(), store.ClientSeen{Kind: store.ClientKindSaved, LastMs: topo.At})
		if err := hist.PutClientSeen(ctx, rows, gone); err != nil {
			return err
		}
		tracker.Written(rows)
	}
	if told == 0 {
		return fmt.Errorf("the seed of %s told no change of clients", cluster)
	}
	fmt.Printf("seed: clients of %s, %d readings, %d changes told, %s\n", cluster, int(end.Sub(start)/clientsEvery)+1, told, time.Since(began).Round(time.Millisecond))
	return nil
}
