package main

import (
	"context"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/sim"
	"koncierge/internal/store"
)

// The cases of the chronicle (v33, lot D4a) on the cluster of the preset meta (the one of the server: sim: meta), all dated from `end` by fixed offsets, so that
// no spec reads the clock: a change of configuration of payments.orders with the gesture that made it (alice), a note and a
// change declared by a person over a span (from -34 to -30 min), well before the change, a hole of the collection, and a pile of three topics created within twenty seconds.
const (
	chronicleOrders = "payments.orders"
	chronicleSpan   = 40 * time.Minute
)

func seedChronicle(ctx context.Context, data, cluster string, end time.Time) error {
	clk := clock.NewManual(end.Add(-chronicleSpan))
	ret := config.Retention{Fine: 3 * time.Hour, Coarse: 72 * time.Hour, Aggregates: 15 * 24 * time.Hour, Topology: 15 * 24 * time.Hour}
	hist, err := store.OpenHistory(ctx, data, cluster, clk, ret)
	if err != nil {
		return err
	}
	defer hist.Close()
	st, err := store.Open(ctx, data, clk)
	if err != nil {
		return err
	}
	defer st.Close()
	sc, err := sim.New("meta", clk)
	if err != nil {
		return err
	}
	final, err := sc.Topology(ctx)
	if err != nil {
		return err
	}
	at := func(minutesBefore float64) { clk.Set(end.Add(-time.Duration(minutesBefore * float64(time.Minute)))) }
	capture := func() error {
		topo := *final
		topo.At = clk.Now().UnixMilli()
		topo.Config.At = topo.At
		topo.MovesAt = topo.At
		_, _, err := hist.Ingest(ctx, &topo, store.CaptureOK, 100*time.Millisecond)
		return err
	}
	since := func(typ string, minutes float64) int64 {
		if typ == store.EvCollectionGap {
			return end.Add(-38 * time.Minute).UnixMilli()
		}
		return 0
	}
	type ev struct {
		minutes float64
		typ     string
		subject string
		details any
	}
	for _, e := range []ev{
		{35, store.EvCollectionGap, "cluster", map[string]any{}}, // seen again at -35 min, after a hole that began at -38 (an interval)
		{25, store.EvTopicConfigChanged, chronicleOrders, map[string]any{"key": "retention.ms", "old": "604800000", "new": "86400000"}},
	} {
		at(e.minutes)
		if err := capture(); err != nil {
			return err
		}
		if _, err := hist.RecordEvent(ctx, e.typ, "info", e.subject, since(e.typ, e.minutes), e.details); err != nil {
			return err
		}
	}
	at(24.9) // the gesture of the change, a few seconds after its date
	if err := st.Audit(ctx, "alice", "action.topic.config", cluster+"/"+chronicleOrders, map[string]any{"key": "retention.ms"}); err != nil {
		return err
	}
	at(20)
	_, err = st.AddAnnotation(ctx, store.Annotation{Cluster: cluster, Nature: "change", Scope: "topic", Name: chronicleOrders,
		From: end.Add(-34 * time.Minute).UnixMilli(), To: end.Add(-30 * time.Minute).UnixMilli(), Text: "Retention cut by the team, ticket CHG-1042", Ref: "CHG-1042", Author: "alice"})
	if err != nil {
		return err
	}
	for _, e := range []ev{
		{10, store.EvTopicCreated, "payments.pile-1", map[string]any{}},
		{9.9, store.EvTopicCreated, "payments.pile-2", map[string]any{}},
		{9.8, store.EvTopicCreated, "payments.pile-3", map[string]any{}},
	} {
		at(e.minutes)
		if err := capture(); err != nil {
			return err
		}
		if _, err := hist.RecordEvent(ctx, e.typ, "info", e.subject, since(e.typ, e.minutes), e.details); err != nil {
			return err
		}
	}
	return nil
}
