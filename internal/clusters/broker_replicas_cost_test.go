package clusters

import (
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"koncierge/internal/sim"
)

// The cost of the route on a broker of thousands of replicas, JSON included: reported, without a threshold. A second
// call reads no series.
func TestBrokerReplicasCost(t *testing.T) {
	start := time.Now()
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: replicas-crowd\n")
	t.Logf("opening: %v", time.Since(start))
	// Three hours of captures: an hour of sizes to compare with.
	for range 4 {
		r.run(2)
		r.clk.Advance(time.Hour)
	}
	r.run(2)
	path := fmt.Sprintf("/api/v1/clusters/demo/brokers/%d/replicas", sim.ReplicasCrowdFollower)
	var got brokerReplicasOut
	if status := r.get(path+"?cmp=hour", &got); status != 200 {
		t.Fatalf("status %d", status)
	}
	s := got.Summary
	if s.Replicas < 2800 || s.Late != 74 || got.ThenMissing || s.Growth == nil {
		t.Fatalf("crowd: %d replicas, %d late, then missing %v, growth %v", s.Replicas, s.Late, got.ThenMissing, s.Growth)
	}
	reads := r.c.replicaGrowth.reads
	call := func(query string) {
		start := time.Now()
		resp, err := http.Get(r.http.URL + path + query)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %v", query, resp.StatusCode, err)
		}
		t.Logf("%q: %d replicas, %d topics, %v, %d bytes", query, s.Replicas, s.Topics, time.Since(start), len(body))
	}
	call("?cmp=hour")
	call("?cmp=hour&brief=true")
	if r.c.replicaGrowth.reads != reads {
		t.Errorf("series read again: %d then %d", reads, r.c.replicaGrowth.reads)
	}
}
