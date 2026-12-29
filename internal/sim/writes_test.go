package sim

import (
	"context"
	"math"
	"slices"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// TestTheWritesPresetReplaysAndSlowsTheDiskOfBroker5 replays the whole time of the preset, a step at a time as the collector does,
// then reads the steps of the writes of every broker over a minute: broker 5 takes 25 ms more at the leader, the eight brokers that
// lead partitions it holds a copy of wait more than 5 ms for the copies, the other three do not change.
func TestTheWritesPresetReplaysAndSlowsTheDiskOfBroker5(t *testing.T) {
	clk := clock.NewManual(agentStart)
	c, err := New("writes", clk)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	slowAt := agentStart.Add(WritesReplay - writesSlowFor)
	var before map[int32][5]float64
	for clk.Now().Before(agentStart.Add(WritesReplay)) {
		if before == nil && !clk.Now().Before(slowAt.Add(-time.Hour)) {
			before = map[int32][5]float64{}
			for _, b := range c.brokers {
				before[b.id], _, _ = steps(t, c, clk, b.id)
			}
		}
		clk.Advance(5 * time.Minute)
		if _, err := c.Offsets(context.Background(), nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("replay of %v: %v", WritesReplay, time.Since(start))
	if len(c.slowDisks) != 1 || c.slowDisks[writesSlowBroker].LeaderMs != 25 {
		t.Fatalf("slow disks: %v", c.slowDisks)
	}
	share := map[int32]bool{}
	for _, tp := range c.topics {
		for i := range tp.parts {
			if p := &tp.parts[i]; slices.Contains(p.replicas, 5) {
				for _, r := range p.replicas {
					share[r] = true
				}
			}
		}
	}
	if delete(share, 5); len(share) != 8 || share[10] || share[11] || share[12] {
		t.Errorf("brokers that share partitions with 5: %v", share)
	}
	waiting, same := 0, 0
	for _, b := range c.brokers {
		st, total, _ := steps(t, c, clk, b.id)
		if math.Abs(sumOf(st)-total) > 1e-6 {
			t.Errorf("broker %d: steps %v, total %v", b.id, st, total)
		}
		was := before[b.id]
		switch {
		case b.id == 5:
			if d := st[1] - was[1]; math.Abs(d-25) > 0.01 {
				t.Errorf("broker 5: %v ms more at the leader", d)
			}
		case st[2] > 5:
			waiting++
		case math.Abs(st[2]-was[2]) < 0.1 && math.Abs(st[1]-was[1]) < 0.01:
			same++
		default:
			t.Errorf("broker %d: %v, was %v", b.id, st, was)
		}
	}
	if waiting != 8 || same != 3 {
		t.Errorf("%d brokers wait, %d do not change", waiting, same)
	}
	// the topics are read as their batches are counted
	per, _ := topicsOf(t, c, clk, []string{"web.events.v1", "logs.application.v1", "orders.grouped.v1", "payments.trickle.v1"})
	for name, want := range map[string]float64{"web.events.v1": 4.3, "logs.application.v1": 1, "orders.grouped.v1": 60, "payments.trickle.v1": 1} {
		if r := per[name].Messages / per[name].Lots; math.Abs(r-want) > 1e-6 {
			t.Errorf("%s: %v messages a batch", name, r)
		}
	}
}

func TestTheVideoClusterWithSlowWritesHasItsLogsAndItsSlowDisk(t *testing.T) {
	r := newVideoRun(t, VideoPar1Writes)
	r.to(r.end)
	if sd := r.c.slowDisks[5]; sd.LeaderMs != 25 || sd.WaitMs != 60 {
		t.Errorf("slow disk of broker 5: %+v", sd)
	}
	tp := r.c.byName["logs.application.v1"]
	if tp == nil || len(tp.parts) != 24 || tp.msgBytes != 10<<10 || tp.perBatch != 1 {
		t.Fatalf("logs: %+v", tp)
	}
	if r.c.byName["web.clickstream.raw.v1"].perBatch != 4.3 || r.c.byName["orders.created.dlq"].perBatch != 1 {
		t.Error("per batch of the topics of par1")
	}
	if r.c.byGroup["logs-indexer-consumer"] == nil {
		t.Error("no group of the logs")
	}
}
