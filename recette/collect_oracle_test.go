//go:build bench

package recette

import (
	"os"
	"strings"
	"testing"
)

// The oracle of the collects reads the agents with a reading of its own, apart from the code of Koncierge: it
// must read the pages that were recorded from real agents (internal/brokermetrics/testdata,
// internal/hostmetrics/testdata) and find in them the series that the specifications name, or the trials would compare
// nothing. This one needs no bench.
func TestTheOracleOfTheCollectsReadsTheRecordedPages(t *testing.T) {
	for name, version := range map[string]string{"kafka39-prom-ours-b.txt": "3.9", "kafka44-prom-ours-b.txt": "4.4"} {
		raw, err := os.ReadFile("../internal/brokermetrics/testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		tap := &colTap{snaps: []colSnap{{vals: colParseProm(raw)}}}
		found := 0
		for _, s := range colSpecs {
			if key, _ := colDirectKey(tap, s, "prom"); key != "" {
				found++
			}
		}
		// Every metric but the four that a KRaft broker that is not a controller does not have.
		if found < len(colSpecs)-1 {
			t.Errorf("Kafka %s: %d of the %d specifications find their series in the recorded page", version, found, len(colSpecs))
		}
		if key, rank := colDirectKey(tap, colSpecs[9], "prom"); key == "" || (version == "3.9") != (rank == 1) {
			t.Errorf("Kafka %s: the idle time of the request threads is read from %q (rank %d)", version, key, rank)
		}
	}
	raw, err := os.ReadFile("../internal/hostmetrics/testdata/node-exporter-b.txt")
	if err != nil {
		t.Fatal(err)
	}
	snap := colSnap{vals: colParseProm(raw)}
	if colSum(snap, "node_cpu_seconds_total{") <= 0 || snap.vals["node_memory_MemTotal_bytes"] <= 0 {
		t.Errorf("the page of the node_exporter: no CPU or no memory")
	}
	if _, ok := colMount(snap, "node_filesystem_size_bytes", "/"); !ok {
		var mounts []string
		for k := range snap.vals {
			if strings.HasPrefix(k, "node_filesystem_size_bytes{") {
				mounts = append(mounts, k)
			}
		}
		t.Errorf("no single file system for the mount point /: %v", mounts)
	}
}
