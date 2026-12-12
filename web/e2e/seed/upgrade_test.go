package main

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/store"
)

func TestSeedUpgradeWritesTheFirstReading(t *testing.T) {
	ctx := context.Background()
	data := t.TempDir()
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	if err := seedUpgrade(ctx, data, "up", now); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, data, clock.NewManual(now))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	last, err := st.LastReleases(ctx, "up")
	if err != nil || len(last) != upgradeBrokers {
		t.Fatalf("%d rows, err %v", len(last), err)
	}
	for id, r := range last {
		if r.Line != "3.9" || r.From >= now.Add(-25*time.Hour).UnixMilli() {
			t.Errorf("broker %d: %+v", id, r)
		}
	}
}
