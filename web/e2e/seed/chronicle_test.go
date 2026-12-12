package main

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

var chronicleEnd = time.Date(2026, 11, 12, 14, 32, 15, 0, time.UTC)

func TestTheChronicleSeedHoldsItsCasesAtFixedDates(t *testing.T) {
	ctx, data := context.Background(), t.TempDir()
	if err := seedChronicle(ctx, data, "chrono", chronicleEnd); err != nil {
		t.Fatal(err)
	}
	ret := config.Retention{Fine: 3 * time.Hour, Coarse: 72 * time.Hour, Aggregates: 15 * 24 * time.Hour, Topology: 15 * 24 * time.Hour}
	h, err := store.OpenHistory(ctx, data, "chrono", clock.NewManual(chronicleEnd), ret)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	evs, _, err := h.Events(ctx, 0, chronicleEnd.UnixMilli(), nil, 500, nil)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]store.Event{}
	for _, e := range evs {
		by[e.Type+"|"+e.Subject] = e
	}
	want := map[string]time.Duration{
		store.EvTopicConfigChanged + "|" + chronicleOrders: 25 * time.Minute,
		store.EvCollectionGap + "|cluster":                 35 * time.Minute,
		store.EvTopicCreated + "|payments.pile-1":          10 * time.Minute,
	}
	for k, d := range want {
		e, ok := by[k]
		if !ok || e.TsHi != chronicleEnd.Add(-d).UnixMilli() {
			t.Errorf("%s: %+v, want %d", k, e, chronicleEnd.Add(-d).UnixMilli())
		}
	}
	for _, k := range []string{"payments.pile-2", "payments.pile-3"} {
		if _, ok := by[store.EvTopicCreated+"|"+k]; !ok {
			t.Errorf("the pile lacks %s", k)
		}
	}
	st, err := store.Open(ctx, data, clock.NewManual(chronicleEnd))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	notes, err := st.Annotations(ctx, "chrono", 0, chronicleEnd.UnixMilli())
	if err != nil || len(notes) != 1 || notes[0].Ref != "CHG-1042" {
		t.Errorf("annotation %+v %v", notes, err)
	}
	var n int
	if err := st.Meta.QueryRow(`SELECT count(*) FROM audit WHERE actor='alice' AND action='action.topic.config' AND ts=?`, chronicleEnd.Add(-1494*time.Second).UnixMilli()).Scan(&n); err != nil || n != 1 {
		t.Errorf("the gesture of alice at 24.9 min: %d %v", n, err)
	}
}
