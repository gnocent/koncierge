//go:build bench

package recette

import (
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// The v33, lot F3a, step 0b: the facts of the versions of the brokers, on a cluster of three brokers of our own (see banc_f3a_test.go),
// mounted by the probe itself (no shared compose): three nodes in 3.9.2, then node 3 restarted in 4.0.2 over the same data, which is
// the mixed cluster of a rolling upgrade. For each state:
//   - what ApiVersions says of the features of each broker (metadata.version: supported range, finalized level);
//   - what the jmx_exporter agent, with the rules of banc-consoles/collect/jmx-exporter-kafka.yml (the rule of the MBean
//     kafka.server:type=app-info), exports of the version of each broker.
//
// An experiment: it logs "fact:" lines and fails only when the bench does not come up. About 4 minutes.
func TestF3aFactsVersions(t *testing.T) {
	old, next := env("KC_KAFKA_OLD", "apache/kafka:3.9.2"), env("KC_KAFKA_NEW", "apache/kafka:4.0.2")
	f3aSetup(t)
	for id := 1; id <= 3; id++ {
		f3aRun(t, id, old, true)
	}
	cl, adm := f3aClients(t)
	f3aWaitBrokers(t, adm, 3)
	scrape := func(label string) {
		for id := 1; id <= 3; id++ {
			var page string
			for try := 0; try < 20; try++ {
				resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/metrics", f3aJmx[id]))
				if err == nil {
					b, _ := io.ReadAll(resp.Body)
					resp.Body.Close()
					page = string(b)
					if strings.Contains(page, "koncierge_broker") {
						break
					}
				}
				time.Sleep(3 * time.Second)
			}
			var lines []string
			for _, l := range strings.Split(page, "\n") {
				if strings.Contains(l, "version_info") || strings.Contains(l, "app_info") || strings.Contains(l, "kafka_server_app") {
					lines = append(lines, l)
				}
			}
			t.Logf("fact: %s: agent of node %d: page of %d bytes, lines of the version: %q", label, id, len(page), lines)
		}
	}
	t.Logf("fact: all three in %s", old)
	f3aFeatures(t, cl, 1, 2, 3)
	scrape("all old")

	f3aStop(3)
	if out, err := exec.Command("docker", "rm", f3aName(3)).CombinedOutput(); err != nil {
		t.Fatalf("remove node 3: %v %s", err, out)
	}
	f3aRun(t, 3, next, true)
	f3aWaitBrokers(t, adm, 3)
	time.Sleep(20 * time.Second)
	t.Logf("fact: node 3 now in %s (same data), nodes 1 and 2 in %s: the mixed cluster", next, old)
	f3aFeatures(t, cl, 1, 2, 3)
	scrape("mixed")
}
