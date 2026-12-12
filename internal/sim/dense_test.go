package sim

import (
	"testing"
	"time"
)

// The preset dense: 96 brokers in 3 racks of 8 machines of 4, a few hundred
// topics, and a machine that fails after 2 minutes and returns after 7.
func TestDensePreset(t *testing.T) {
	c, clk := preset(t, "dense")
	topo := read(t, c)
	if len(topo.Brokers) != 96 {
		t.Fatalf("%d brokers", len(topo.Brokers))
	}
	machines := map[string]map[string]bool{}
	for _, b := range topo.Brokers {
		if machines[b.Rack] == nil {
			machines[b.Rack] = map[string]bool{}
		}
		machines[b.Rack][b.Host] = true
	}
	if len(machines) != 3 {
		t.Fatalf("%d racks: %v", len(machines), machines)
	}
	for rack, hosts := range machines {
		if len(hosts) != 8 {
			t.Errorf("rack %s: %d machines", rack, len(hosts))
		}
	}
	if n := len(topo.Topics); n < 300 || n > 400 {
		t.Errorf("%d topics", n)
	}

	clk.Advance(3 * time.Minute)
	if got := len(read(t, c).Brokers); got != 92 {
		t.Errorf("%d brokers with a machine down", got)
	}
	clk.Advance(5 * time.Minute)
	if got := len(read(t, c).Brokers); got != 96 {
		t.Errorf("%d brokers with the machine back", got)
	}
}
