package sim

import (
	"context"
	"slices"
	"testing"
	"time"

	"koncierge/internal/clock"
)

func TestStallFrom(t *testing.T) {
	clk := clock.NewManual(agentStart)
	c, err := New("small", clk)
	if err != nil {
		t.Fatal(err)
	}
	// The copies on broker 2, split by who leads them.
	late := func() (from1, others int) {
		topo, err := c.Topology(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, tp := range topo.Topics {
			for _, p := range tp.Partitions {
				if slices.Contains(p.Replicas, 2) && !slices.Contains(p.ISR, 2) {
					if p.Leader == 1 {
						from1++
					} else {
						others++
					}
				}
			}
		}
		return
	}
	if err := c.StallFrom(1, 2); err != nil {
		t.Fatal(err)
	}
	n, others := late()
	if n == 0 || others != 0 {
		t.Fatalf("stalled: %d led by 1, %d by others", n, others)
	}
	clk.Advance(time.Hour)
	// A restart of the broker does not end the stall.
	if err := c.BrokerDown(2); err != nil {
		t.Fatal(err)
	}
	if err := c.BrokerUp(2); err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Hour)
	if got, others := late(); got != n || others != 0 {
		t.Fatalf("after a restart: %d and %d, want %d", got, others, n)
	}
	if err := c.ResumeFrom(1, 2); err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Hour)
	if got, others := late(); got != 0 || others != 0 {
		t.Errorf("resumed: %d and %d", got, others)
	}
	if c.StallFrom(1, 1) == nil || c.StallFrom(1, 99) == nil {
		t.Error("bad brokers accepted")
	}
}
