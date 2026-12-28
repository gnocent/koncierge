package clusters

import (
	"fmt"
	"io"
	"net/http"
	"syscall"
	"testing"
	"time"

	"koncierge/internal/sim"
)

// processCPU is the processor time that the process has taken, user and system: the clock says little on a loaded machine.
func processCPU(t *testing.T) time.Duration {
	var u syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &u); err != nil {
		t.Fatal(err)
	}
	return time.Duration(u.Utime.Nano() + u.Stime.Nano())
}

// The cost of the route on a broker of thousands of replicas, JSON included: reported, without a threshold.
func TestBrokerFlowCost(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: replicas-crowd\n")
	r.run(8)
	call := func(what, query string) {
		start, cpu := time.Now(), processCPU(t)
		resp, err := http.Get(r.http.URL + fmt.Sprintf("/api/v1/clusters/demo/brokers/%d/flow", sim.ReplicasCrowdFollower) + query)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %v", what, resp.StatusCode, err)
		}
		t.Logf("%s: %v of processor, %v by the clock, %d bytes", what, processCPU(t)-cpu, time.Since(start), len(body))
	}
	call("first call", "")
	call("second call", "")
	call("past date", fmt.Sprintf("?at=%d", r.clk.Now().UnixMilli()-30_000))
}
