package store

import (
	"context"
	"os"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// Not a test: writes 90 days of journal in the database of the directory that KC_AUDIT_DEMO names, for a demo of the usual
// hours (the journal is dated by the clock of the store, which a simulated cluster does not speed up).
func TestAuditDemoHistory(t *testing.T) {
	dir := os.Getenv("KC_AUDIT_DEMO")
	if dir == "" {
		t.Skip("KC_AUDIT_DEMO not set")
	}
	ctx := context.Background()
	now := time.Now().UTC().Truncate(24 * time.Hour)
	clk := clock.NewManual(now)
	st, err := Open(ctx, dir, clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	people := []struct {
		name, cluster string
		first, last   int // hours served, UTC
	}{{"alice", "kafka-prod-par1", 8, 17}, {"bruno", "kafka-prod-ams1", 9, 18}, {"chloe", "kafka-prod-par1", 7, 15}}
	for day := now.AddDate(0, 0, -90); day.Before(now); day = day.AddDate(0, 0, 1) {
		if d := day.Weekday(); d == time.Saturday || d == time.Sunday {
			continue
		}
		for _, p := range people {
			for h := p.first; h < p.last; h += 2 {
				clk.Set(day.Add(time.Duration(h) * time.Hour))
				action, target := "messages.read", p.cluster+"/orders"
				if h == p.first {
					action, target = "login", ""
				}
				if err := st.Audit(ctx, p.name, action, target, nil); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}
