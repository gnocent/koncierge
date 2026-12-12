package clusters

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/collector"
	"koncierge/internal/config"
)

// The replay of a simulated cluster starts when the collection runs, not when the cluster opens: what lies between the two (the opening of the
// clusters that follow, the setup of the server) must not eat the 30 s of the first slice of aggregates, or that slice never gets a point, two
// finished slices are missing at the dates that follow, and the speed of a couple is unknown there.
func TestAReplayFirstSliceHasItsPointWhateverTheStartupTakes(t *testing.T) {
	if testing.Short() {
		// At 600 times the speed, the 30 s of the slice are 50 ms of the wall: the slower build of the race detector spends them on
		// the first capture alone, and the test would say nothing of the startup.
		t.Skip("bound to the wall clock")
	}
	cfg, err := config.Parse([]byte("clusters:\n  - id: demo\n    sim: demo\n    sim_replay: 15m\n    sim_speed: 600\n    collect: {topology_interval: 30s, offsets_interval: 15s}\n"))
	if err != nil {
		t.Fatal(err)
	}
	reg := New(cfg.Clusters)
	reg.HoldReplays()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := reg.Open(ctx, t.TempDir(), nil, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	c, _ := reg.Get("demo")
	sc, ok := c.clk.(*clock.Scaled)
	if !ok {
		t.Fatalf("clock %T", c.clk)
	}
	first := sc.Now()                  // where the replay starts: 30 s before the end of a slice
	time.Sleep(600 * time.Millisecond) // the rest of the startup: 6 minutes of the replay at this speed
	done := make(chan struct{})
	go func() {
		defer close(done)
		reg.Run(ctx)
	}()
	deadline := time.Now().Add(20 * time.Second)
	for !sc.CaughtUp() && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)
	cancel()
	<-done

	slice := first.Truncate(time.Duration(collector.StepAgg) * time.Second)
	b, err := c.Collector().Series(context.Background(), collector.KindTopicEnd, "orders", collector.StepAgg, slice.Unix(), slice.Unix()+3*int64(collector.StepAgg))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := b.At(slice.Unix()); !ok {
		t.Errorf("no point in the first slice of the replay (%s), %d slots hold one", slice, b.Present())
	}
}
