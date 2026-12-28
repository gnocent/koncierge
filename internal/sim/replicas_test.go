package sim

import (
	"context"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/clock"
)

func TestReplicasPresets(t *testing.T) {
	for _, tc := range []struct {
		preset           string
		brokers, late    int
		source, follower int32
		least, most      int // replicas of a broker that holds some
		families         int
	}{
		{"replicas-isr", 12, 5, ReplicasSource, ReplicasFollower, 20, 100, 0},
		{"replicas-crowd", 36, 74, ReplicasCrowdSource, ReplicasCrowdFollower, 2800, 3200, 40},
	} {
		clk := clock.NewManual(agentStart)
		c, err := New(tc.preset, clk)
		if err != nil {
			t.Fatal(err)
		}
		clk.Advance(2 * ReplicasStallAfter)
		topo, err := c.Topology(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		held, families, late := map[int32]int{}, map[string]bool{}, 0
		for _, tp := range topo.Topics {
			if !tp.Internal {
				families[tp.Name[:strings.LastIndexByte(tp.Name, '.')]] = true
			}
			for _, p := range tp.Partitions {
				for _, r := range p.Replicas {
					held[r]++
				}
				if len(p.ISR) == len(p.Replicas) {
					continue
				}
				late++
				if p.Leader != tc.source || slices.Contains(p.ISR, tc.follower) || len(p.ISR) != len(p.Replicas)-1 {
					t.Fatalf("%s: %s/%d late: %+v", tc.preset, tp.Name, p.ID, p)
				}
			}
		}
		if len(topo.Brokers) != tc.brokers || late != tc.late || (tc.families > 0 && len(families) != tc.families) {
			t.Errorf("%s: %d brokers, %d late, %d families", tc.preset, len(topo.Brokers), late, len(families))
		}
		for _, b := range topo.Brokers {
			n := held[b.ID]
			if tc.preset == "replicas-isr" && b.ID == ReplicasEmpty {
				if n != 0 {
					t.Errorf("broker %d holds %d", b.ID, n)
				}
			} else if n < tc.least || n > tc.most {
				t.Errorf("%s: broker %d holds %d", tc.preset, b.ID, n)
			}
		}
	}
}
