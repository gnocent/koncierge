package clusters

import (
	"testing"
	"time"

	"koncierge/internal/diag"
)

// insideLargeBudget is what the inside of a broker may take, from the topology, on a cluster of 100,000 partitions.
const insideLargeBudget = time.Second

// The inside of a broker costs what the broker holds, not the cluster times its brokers: on the preset large, each size is asked once
// per replica of the broker, each rate once per partition, and the whole stays under the budget. No load: the simulator only.
func TestBrokerInsideCostOnLarge(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the preset large")
	}
	topo, _ := simView(t, "large")
	const id = 1
	held := 0
	for i := range topo.Topics {
		for j := range topo.Topics[i].Partitions {
			for _, b := range topo.Topics[i].Partitions[j].Replicas {
				if b == id {
					held++
				}
			}
		}
	}
	if held == 0 {
		t.Fatal("the broker holds nothing on large")
	}
	sizeCalls := 0
	size := func(string, int32) (int64, bool, bool) { sizeCalls++; return 1000, true, false }
	start := time.Now()
	in := diag.BrokerInside(topo, topo, size, size, id)
	took := time.Since(start)
	t.Logf("large: broker %d holds %d replicas in %d topics: %d size calls in %v", id, held, len(in.Topics), sizeCalls, took)
	if sizeCalls > 2*held {
		t.Errorf("%d size calls for %d replicas held (two readings)", sizeCalls, held)
	}
	if took > insideLargeBudget {
		t.Errorf("inside on large took %v (budget %v)", took, insideLargeBudget)
	}

	// The write: every partition is asked its rate once, and the mean size of a message once per partition at most.
	rateCalls, meanCalls := 0, 0
	partitions := 0
	for i := range topo.Topics {
		partitions += len(topo.Topics[i].Partitions)
	}
	start = time.Now()
	loads := diag.PartitionLoads(topo, diag.LoadInputs{
		In:   func(string, int32) (float64, bool) { rateCalls++; return 1, true },
		Mean: func(string) (int64, bool) { meanCalls++; return 100, true },
	}, nil)
	w := diag.BrokerWrite(loads, loads, id, true, true)
	took = time.Since(start)
	t.Logf("large: %d partitions, %d rate calls, %d mean calls, %d led in %v", partitions, rateCalls, meanCalls, len(w.Rows), took)
	if rateCalls > partitions || meanCalls > partitions {
		t.Errorf("%d rate and %d mean calls for %d partitions", rateCalls, meanCalls, partitions)
	}
	if took > insideLargeBudget {
		t.Errorf("write on large took %v (budget %v)", took, insideLargeBudget)
	}
}
