package clusters

import (
	"testing"
	"time"
)

// The route of the topology at the scale of the preset large (2,000 groups): the time of each side is reported, cold (the groups are all read:
// seconds, which is why the answers are kept by reading, topology_memo.go) and from the memo (what the screen pays at each pace).
func TestConsumerTopologyLarge(t *testing.T) {
	if testing.Short() {
		t.Skip("large")
	}
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: large\n    collect: {consumer_offsets: true}\n")
	r.run(4)
	t0 := time.Now()
	if s := r.get("/api/v1/clusters/demo/groups?limit=50", nil); s != 200 {
		t.Fatalf("groups: %d", s)
	}
	t.Logf("the list of the groups, for comparison: %s", time.Since(t0).Round(time.Millisecond))
	for _, q := range []string{"side=machines", "side=brokers", "side=machines&state=Stable"} {
		t0 := time.Now()
		a, s := r.consumerTopology(t, q)
		cold := time.Since(t0)
		if s != 200 {
			t.Fatalf("%s: %d", q, s)
		}
		t0 = time.Now()
		r.consumerTopology(t, q)
		warm := time.Since(t0)
		t.Logf("%s: %d groups, %d machines, %d brokers: cold %s, from the memo %s", q, a.Groups, a.HostsTotal, len(a.Brokers), cold.Round(time.Millisecond), warm.Round(time.Millisecond))
		if warm > 500*time.Millisecond {
			t.Errorf("%s from the memo: %s", q, warm)
		}
	}
}

// The answer of the topology is kept for the reading it was made from, by set of filters, and dropped by the next reading.
func TestConsumerTopologyMemo(t *testing.T) {
	r := topologieRig(t)
	a, _ := r.consumerTopology(t, "side=brokers")
	if len(r.c.topoMemo.entries) != 1 {
		t.Fatalf("entries: %d", len(r.c.topoMemo.entries))
	}
	b, _ := r.consumerTopology(t, "side=brokers")
	if len(b.Brokers) != len(a.Brokers) || b.Groups != a.Groups {
		t.Errorf("the memo answers differently: %d/%d brokers", len(b.Brokers), len(a.Brokers))
	}
	r.consumerTopology(t, "side=machines")
	if len(r.c.topoMemo.entries) != 2 {
		t.Errorf("a set of filters of its own: %d entries", len(r.c.topoMemo.entries))
	}
	r.run(2) // a new reading of the topology and of the offsets
	r.consumerTopology(t, "side=machines")
	if len(r.c.topoMemo.entries) != 1 {
		t.Errorf("after a new reading: %d entries", len(r.c.topoMemo.entries))
	}
}
