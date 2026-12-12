package assistant

import (
	"context"
	"strings"
	"testing"
	"time"

	"koncierge/internal/store"
)

// The tool of a group gives the commits where the stream of __consumer_offsets reads them, and says nothing
// of them where it does not.
func TestTheToolOfAGroupGivesTheCommitsTheStreamReads(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    collect: {consumer_offsets: true}\n  - id: plain\n    sim: small\n")
	b.collect(8)
	m := b.run("group_detail", `{"cluster":"demo","group":"billing"}`)
	c, _ := m["commits"].(map[string]any)
	if c == nil || !strings.HasPrefix(c["source"].(string), "the stream of __consumer_offsets") || c["last_commit"] == "" || c["commits_per_minute"] == nil ||
		!strings.HasSuffix(c["link"].(string), "/c/demo/g/billing?view=history") || c["partitions_committed"].(float64) != 6 {
		t.Errorf("commits: %+v", c)
	}
	if oldest, _ := c["partitions_committed_longest_ago"].([]any); len(oldest) != 5 {
		t.Errorf("the partitions committed the longest ago: %v", c["partitions_committed_longest_ago"])
	}
	// Where the captures are all there is, nothing is said.
	m = b.run("group_detail", `{"cluster":"plain","group":"billing"}`)
	if _, has := m["commits"]; has {
		t.Errorf("commits from the captures: %+v", m["commits"])
	}
}

// diagnoseAfter diagnoses a group of a cluster that reads the stream, once the stream read that many of
// its rebalances, written at the date of the last capture, which is the end of the window of the diagnosis.
func diagnoseAfter(t *testing.T, rebalances int) map[string]any {
	t.Helper()
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    collect: {consumer_offsets: true}\n")
	b.collect(4)
	c := b.reg.List()[0]
	topo := *c.Collector().Latest().Topology
	var rs []store.Rebalance
	for i := 0; i < rebalances; i++ {
		rs = append(rs, store.Rebalance{At: topo.At, Group: "billing", Generation: int32(2 + i), Previous: int32(1 + i), Members: 2})
	}
	if _, _, err := c.History().IngestWith(context.Background(), &topo, store.CaptureOK, time.Second, &store.Exact{Rebalances: rs}); err != nil {
		t.Fatal(err)
	}
	return b.run("diagnose_group", `{"cluster":"demo","group":"billing"}`)
}

// A rebalance of the stream is one event: the diagnosis does not take two for a group that rebalances. It
// says "rebalancing" from two rebalances in 6 hours, and says that it is rebalances it counts.
func TestTheDiagnosisCountsTheRebalancesOfTheStreamAsRebalances(t *testing.T) {
	cause := func(m map[string]any) map[string]any {
		for _, c := range m["causes"].([]any) {
			if c := c.(map[string]any); c["cause"] == "rebalancing" {
				return c
			}
		}
		return nil
	}
	if m := diagnoseAfter(t, 1); m["rebalances_6h"] != 1.0 || cause(m) != nil {
		t.Errorf("one rebalance in 6 hours is not a group that rebalances: %v %v", m["rebalances_6h"], m["causes"])
	}
	for n, said := range map[int]string{2: "2 rebalances in 6 hours", 3: "3 rebalances in 6 hours"} {
		m := diagnoseAfter(t, n)
		c := cause(m)
		if m["rebalances_6h"] != float64(n) || c == nil || !strings.Contains(c["evidence"].(string), said) || strings.Contains(c["evidence"].(string), "changes of state or members") {
			t.Errorf("%d rebalances: %v %v", n, m["rebalances_6h"], c)
		}
	}
}
