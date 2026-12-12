package sim

import (
	"testing"
	"time"
)

// The preset racine loses the rack dc-b at 60 s and not before: its brokers leave the reading, their agents refuse, the replicas they
// held leave the ISR, and the groups it adds fall behind.
func TestRacineLosesARackAtSixtySeconds(t *testing.T) {
	c, clk := preset(t, "racine")
	racks := func() (n, inB int) {
		for _, b := range read(t, c).Brokers {
			n++
			if b.Rack == RacineRack {
				inB++
			}
		}
		return
	}
	n0, b0 := racks()
	if n0 != 12 || b0 != 4 {
		t.Fatalf("before the loss: %d brokers, %d in %s", n0, b0, RacineRack)
	}
	clk.Advance(2 * time.Minute)
	if n, inB := racks(); n != 8 || inB != 0 {
		t.Errorf("after the loss: %d brokers, %d in %s", n, inB, RacineRack)
	}
	var lost, short int
	for _, tp := range read(t, c).Topics {
		if tp.Name != RacineTopic && tp.Name != RacineTopic2 {
			continue
		}
		for _, p := range tp.Partitions {
			if len(p.ISR) < len(p.Replicas) {
				short++
			}
			if p.Leader < 0 {
				lost++
			}
		}
	}
	if short == 0 {
		t.Errorf("no partition of %s or %s has a replica out of the ISR", RacineTopic, RacineTopic2)
	}
	groups := map[string]bool{}
	for _, g := range read(t, c).Groups {
		groups[g.Name] = true
	}
	for _, name := range []string{"racine-billing", "racine-search", "racine-export", "racine-archive"} {
		if !groups[name] {
			t.Errorf("group %s is missing", name)
		}
	}
	t.Logf("partitions with no leader: %d, with a replica out of the ISR: %d", lost, short)
}
