package clusters

import (
	"os"
	"runtime"
	"testing"
	"time"

	"koncierge/internal/config"
)

// A measure, not a check: the cost of the view of the partitioning and of the distribution of a topic on the preset large
// (KONCIERGE_MEASURE=1 nice go test ./internal/clusters -run PartitioningCost -v). The first answer makes the world of the
// capture, the second reads it from the memory.
func TestPartitioningCostOnLarge(t *testing.T) {
	if os.Getenv("KONCIERGE_MEASURE") == "" {
		t.Skip("a measure: set KONCIERGE_MEASURE=1")
	}
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: large\n")
	r.run(4)
	topo := r.c.coll.Latest().Topology
	parts := 0
	for _, tp := range topo.Topics {
		parts += len(tp.Partitions)
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	var v partitioningView
	// The list of the topics, whose first answer of the capture makes the world, then one that finds it made (the cost of the
	// list before the lot, which made no world, is about the second).
	var list any
	t0 := time.Now()
	r.get("/api/v1/clusters/demo/topics?limit=50", &list)
	listFirst := time.Since(t0)
	t0 = time.Now()
	r.get("/api/v1/clusters/demo/topics?limit=50", &list)
	listSecond := time.Since(t0)
	t0 = time.Now()
	r.get("/api/v1/clusters/demo/partitioning", &v)
	first := time.Since(t0)
	runtime.GC()
	runtime.ReadMemStats(&after)
	t0 = time.Now()
	r.get("/api/v1/clusters/demo/partitioning", &v)
	second := time.Since(t0)
	t0 = time.Now()
	var d distribution
	r.get("/api/v1/clusters/demo/topics/"+topo.Topics[0].Name+"/distribution", &d)
	detail := time.Since(t0)
	t.Logf("large: list of the topics: first %s, then %s", listFirst.Round(time.Millisecond), listSecond.Round(time.Millisecond))
	t.Logf("large: %d topics, %d partitions; view: first %s, second %s; detail of a topic %s; heap kept by the memo: %d MiB; judged %d, under %d, over %d",
		len(topo.Topics), parts, first.Round(time.Millisecond), second.Round(time.Millisecond), detail.Round(time.Millisecond),
		(int64(after.HeapAlloc)-int64(before.HeapAlloc))>>20, v.Header.Judged, v.Header.Under, v.Header.Over)
}

// A world kept is served while both readings are less than partRefresh old (the topology as much as the offsets), and made
// again at the threshold, when a reading goes back, or when the thresholds of the verdicts change.
func TestPartMemoFreshness(t *testing.T) {
	cfg := &config.Partitioning{}
	key := partKey{topoAt: 1_000_000, offsetsAt: 1_000_000, cfg: cfg}
	for _, tc := range []struct {
		name string
		k    partKey
		want bool
	}{
		{"same", key, true},
		{"topology a bit later", partKey{topoAt: key.topoAt + partRefresh - 1, offsetsAt: key.offsetsAt, cfg: cfg}, true},
		{"topology at the threshold", partKey{topoAt: key.topoAt + partRefresh, offsetsAt: key.offsetsAt, cfg: cfg}, false},
		{"offsets at the threshold", partKey{topoAt: key.topoAt, offsetsAt: key.offsetsAt + partRefresh, cfg: cfg}, false},
		{"topology back", partKey{topoAt: key.topoAt - 1, offsetsAt: key.offsetsAt, cfg: cfg}, false},
		{"other thresholds", partKey{topoAt: key.topoAt, offsetsAt: key.offsetsAt, cfg: &config.Partitioning{}}, false},
	} {
		if got := key.fresh(tc.k); got != tc.want {
			t.Errorf("%s: fresh = %v, want %v", tc.name, got, tc.want)
		}
	}
}
