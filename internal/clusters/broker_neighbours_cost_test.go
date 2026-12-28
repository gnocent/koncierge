package clusters

import (
	"io"
	"net/http"
	"strconv"
	"testing"
	"time"

	"koncierge/internal/collector"
)

// The cost of the route on the largest preset, a day of estimates for every broker, JSON included: reported, without a
// threshold.
func TestBrokerNeighboursCost(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the preset large")
	}
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: large\n")
	r.run(2)
	r.clk.Advance(25 * time.Hour)
	r.run(2)
	now := r.clk.Now()
	topo := r.c.coll.Latest().Topology
	for i, b := range topo.Brokers {
		for _, measure := range []string{"bytes_in", "bytes_out"} {
			r.seedSeries(collector.KindBrokerEst, strconv.Itoa(int(b.ID))+"|"+measure, now.Add(-25*time.Hour), now, func(at time.Time) float64 {
				return at.Sub(now.Add(-25*time.Hour)).Seconds() * (1234567 + float64(i)*7919) / collector.MetricScale
			})
		}
	}
	for range 3 {
		start := time.Now()
		resp, err := http.Get(r.http.URL + "/api/v1/clusters/demo/brokers/1/neighbours")
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("%d %v", resp.StatusCode, err)
		}
		t.Logf("large: %d brokers, %v, %d bytes", len(topo.Brokers), time.Since(start), len(body))
	}
}
