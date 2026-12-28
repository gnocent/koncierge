package operations

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/diag"
)

// A broker the operation leaves away when it ends is followed from then on, dated from its stop.
func TestWatcherKeepsTheBrokerAnOperationLeftAway(t *testing.T) {
	ctx := context.Background()
	g := newRig(t)
	g.declare(1000, 10_000_000, "broker")
	w := NewWatcher(WatchDeps{Cluster: "c", Store: g.st, Clock: g.clk,
		Input: func(context.Context) (diag.Input, bool) { return g.f.input(), true }})
	once := func() {
		t.Helper()
		g.f.at = g.clk.Now().UnixMilli()
		g.step()
		must(t, w.Once(ctx) == nil, "once")
	}
	once()
	g.clk.Advance(30 * time.Second)
	g.f.stop(3)
	once()
	down := g.f.at
	g.clk.Advance(30 * time.Second)
	_, err := g.r.End(ctx, g.id, "a")
	must(t, err == nil, "%v", err)
	once()
	rows, err := g.st.SeenRestarts(ctx, "c", 0, 1<<60)
	must(t, err == nil && len(rows) == 1 && rows[0].Broker == 3 && rows[0].Down == down && rows[0].State == SeenDown, "%v %+v", err, rows)
}
