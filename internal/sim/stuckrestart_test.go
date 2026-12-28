package sim

import (
	"context"
	"slices"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/source"
)

// Brokers 1 and 2 come back, 3 does not, 7 stops ten minutes after 3.
func TestStuckPresetLeavesTheThirdBrokerDown(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC))
	c, err := New("stuck", clk)
	if err != nil {
		t.Fatal(err)
	}
	var elapsed time.Duration
	for _, step := range []struct {
		at   time.Duration
		down []int32
	}{
		{35 * time.Second, []int32{1}},
		{80 * time.Second, nil},
		{185 * time.Second, []int32{2}},
		{230 * time.Second, nil},
		{335 * time.Second, []int32{3}},
		{920 * time.Second, []int32{3}},
		{935 * time.Second, []int32{3, 7}},
		{2 * time.Hour, []int32{3, 7}},
	} {
		clk.Advance(step.at - elapsed)
		elapsed = step.at
		topo, err := c.Topology(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		var down []int32
		for id := int32(1); id <= 12; id++ {
			if !slices.ContainsFunc(topo.Brokers, func(b source.Broker) bool { return b.ID == id }) {
				down = append(down, id)
			}
		}
		if !slices.Equal(down, step.down) {
			t.Errorf("at %s: %v down, want %v", step.at, down, step.down)
		}
	}
}
