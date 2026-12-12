//go:build bench

package recette

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"koncierge/internal/source"
)

// fastCluster is the bench cluster collected every 2 s, for the time tests.
func fastCluster(id string) string {
	return benchCluster(id) + "    collect: {topology_interval: 2s, offsets_interval: 2s}\n"
}

type summary struct {
	At     int64          `json:"at"`
	Live   bool           `json:"live"`
	Counts source.Counts  `json:"counts"`
	Quorum *source.Quorum `json:"quorum"`
	Errors []string       `json:"errors"`
}

func waitFor(t *testing.T, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", what)
}

func docker(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
		t.Fatalf("docker %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// TestStep2Replay stops one broker and reads the past through the API: the
// live view, the stored state during the outage, the timeline, the events
// and the offset series.
func TestStep2Replay(t *testing.T) {
	const broker, container = int32(12), "kafka-c-4"
	s := start(t, "auth:\n  mode: none\n", fastCluster("banc"))
	c := s.client()

	var sum summary
	waitFor(t, "the first reading", 30*time.Second, func() bool {
		return c.get("/api/v1/clusters/banc/summary", &sum) == 200 && sum.Counts.Partitions > 0
	})
	if !sum.Live || sum.Counts.Brokers != 12 || sum.Counts.Offline != 0 || sum.Quorum == nil || len(sum.Quorum.Voters) != 3 {
		t.Fatalf("summary: %+v", sum)
	}
	before := time.Now()
	time.Sleep(5 * time.Second)

	docker(t, "stop", container)
	t.Cleanup(func() { exec.Command("docker", "start", container).Run() })
	waitFor(t, "the broker to leave", 45*time.Second, func() bool {
		return c.get("/api/v1/clusters/banc/summary", &sum) == 200 && sum.Counts.Brokers == 11
	})
	during := time.Now()
	waitFor(t, "under-replicated partitions", 30*time.Second, func() bool {
		return c.get("/api/v1/clusters/banc/summary", &sum) == 200 && sum.Counts.UnderReplicated > 0
	})
	during = time.Now()
	time.Sleep(3 * time.Second)

	docker(t, "start", container)
	waitFor(t, "the broker to come back", 60*time.Second, func() bool {
		return c.get("/api/v1/clusters/banc/summary", &sum) == 200 && sum.Counts.Brokers == 12 && sum.Counts.UnderReplicated == 0
	})

	// The past, read at its date.
	var past summary
	if status := c.get(fmt.Sprintf("/api/v1/clusters/banc/summary?at=%d", during.UnixMilli()), &past); status != 200 {
		t.Fatalf("summary at the outage: %d", status)
	}
	if past.Live || past.Counts.Brokers != 11 || past.Counts.UnderReplicated == 0 {
		t.Errorf("summary at the outage: %+v", past)
	}
	if status := c.get(fmt.Sprintf("/api/v1/clusters/banc/summary?at=%d", before.UnixMilli()), &past); status != 200 || past.Counts.Brokers != 12 || past.Counts.UnderReplicated != 0 {
		t.Errorf("summary before the outage: %d %+v", status, past)
	}

	var timeline struct {
		Items []struct {
			Status string `json:"status"`
			Events int    `json:"events"`
		} `json:"items"`
	}
	from, to := before.Add(-time.Minute).UnixMilli(), time.Now().UnixMilli()
	if status := c.get(fmt.Sprintf("/api/v1/clusters/banc/timeline?from=%d&to=%d&buckets=30", from, to), &timeline); status != 200 || len(timeline.Items) != 30 {
		t.Fatalf("timeline: %d %d", status, len(timeline.Items))
	}
	degraded := 0
	for _, b := range timeline.Items {
		if b.Status == "yellow" || b.Status == "red" {
			degraded++
		}
	}
	if degraded == 0 {
		t.Errorf("the timeline shows no outage: %+v", timeline.Items)
	}

	var events struct {
		Items []struct {
			Type    string `json:"type"`
			Subject string `json:"subject"`
		} `json:"items"`
	}
	if status := c.get(fmt.Sprintf("/api/v1/clusters/banc/events?from=%d&to=%d&types=broker_left,broker_joined,isr_shrunk,isr_expanded", from, to), &events); status != 200 {
		t.Fatalf("events: %d", status)
	}
	seen := map[string]int{}
	for _, e := range events.Items {
		seen[e.Type]++
		if (e.Type == "broker_left" || e.Type == "broker_joined") && e.Subject != fmt.Sprint(broker) {
			t.Errorf("event on the wrong broker: %+v", e)
		}
	}
	if seen["broker_left"] != 1 || seen["broker_joined"] != 1 || seen["isr_shrunk"] == 0 || seen["isr_expanded"] == 0 {
		t.Errorf("events: %v", seen)
	}

	// Offsets flow: clickstream advances in the series.
	var series struct {
		Step   int32 `json:"step"`
		Points []struct {
			T int64 `json:"t"`
			V int64 `json:"v"`
		} `json:"points"`
	}
	path := fmt.Sprintf("/api/v1/clusters/banc/series?kind=end&key=clickstream/0&step=15&from=%d&to=%d", from, to)
	if status := c.get(path, &series); status != 200 || len(series.Points) < 2 {
		t.Fatalf("series: %d %+v", status, series)
	}
	if first, last := series.Points[0], series.Points[len(series.Points)-1]; last.V <= first.V {
		t.Errorf("clickstream/0 does not advance: %+v %+v", first, last)
	}
}
