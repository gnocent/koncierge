package sim

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/kafkaclient"
)

// The preset fleet holds what the home screen shows: a move that does not end under a limit of rate on three brokers,
// leaders left away from their preferred replica by a restart, a group that needs hours to catch up.
func TestFleetPresetHoldsWhatTheHomeShows(t *testing.T) {
	spec, err := Preset("fleet")
	if err != nil {
		t.Fatal(err)
	}
	clk := clock.NewManual(t0)
	c := NewSpec(spec, clk)
	// the group is far behind a few minutes in: the lag is read before the hours go by
	clk.Advance(10 * time.Minute)
	s := sample(t, c)
	var lag int64
	for part, end := range s.End["telemetry"] {
		lag += end - s.Commits[FleetCatchUpGroup]["telemetry"][part]
	}
	if lag < 400_000 {
		t.Errorf("the lag of %s after 10 minutes: %d, it was to take over 2 hours to absorb", FleetCatchUpGroup, lag)
	}
	// a reassignment under way, and still there a long time after
	clk.Advance(2 * time.Hour)
	topo, err := c.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var moving int
	for _, tp := range topo.Topics {
		for _, p := range tp.Partitions {
			if tp.Name == FleetMovedTopic && len(p.Adding) > 0 {
				moving++
			}
		}
	}
	if moving != 1 {
		t.Errorf("the move that does not end: %d partitions of %s moving after 2 hours", moving, FleetMovedTopic)
	}
	// the limit of rate on three brokers
	limited := 0
	for _, b := range topo.Brokers {
		if b.Config[kafkaclient.LeaderThrottleRate] == strconv.Itoa(FleetThrottle) {
			limited++
		}
	}
	if limited != 3 {
		t.Errorf("limited brokers: %d", limited)
	}
	// leaders away from their preferred replica, with the preferred one back in the ISR
	away := 0
	for _, tp := range topo.Topics {
		for _, p := range tp.Partitions {
			if len(p.Replicas) > 1 && len(p.Adding) == 0 && p.Leader >= 0 && p.Leader != p.Replicas[0] && slices.Contains(p.ISR, p.Replicas[0]) {
				away++
			}
		}
	}
	if away == 0 {
		t.Error("no leader away from its preferred replica after the restart of broker 2")
	}
}
