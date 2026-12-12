//go:build bench

package recette

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"koncierge/internal/placement"
	"koncierge/internal/store"
)

// TestRealMulticriteria is the rebalance on criteria of criterion 5 of the v4 on
// the bench: a topic whose traffic sits on brokers 1, 5 and 9, a few minutes of
// it for the series of its ends at one a minute, then a rebalance on the
// produced rate, then disk, then replicas. The plan narrows the spread of the
// estimated produced rate and leaves disk and replicas within their tolerance,
// or no wider than they were; applied, its replica lists are those that
// kafka-topics.sh reads, each one keeping the rule of the racks.
func TestRealMulticriteria(t *testing.T) {
	const topic = "rates-test"
	keepBench(t)
	// A pass stopped before its cleanup leaves the topic on the bench: it goes first, and is gone before the creation.
	if _, err := tool(t, "kafka-topics.sh", "--delete", "--topic", topic); err == nil {
		waitFor(t, "the topic left by a pass before, deleted", 60*time.Second, func() bool {
			_, err := tool(t, "kafka-topics.sh", "--describe", "--topic", topic)
			return err != nil
		})
	}
	mustTool(t, "kafka-topics.sh", "--create", "--topic", topic, "--replica-assignment", "1:5:9,5:9:1,9:1:5,1:5:9,5:9:1,9:1:5")
	t.Cleanup(func() { tool(t, "kafka-topics.sh", "--delete", "--topic", topic) })
	s := start(t, "auth:\n  mode: none\n", openBench())
	c := s.client()
	waitFor(t, "the topic", 30*time.Second, func() bool { return c.get("/api/v1/clusters/banc/topics/"+topic, nil) == 200 })
	// Six minutes of 400 messages of 500 bytes a second: four points of the
	// minute series at least, and past the 5 min that the rates read at the start
	// of the server (still without this traffic) are kept (rateKept).
	sent := fill(t, topic, 500, 6*60*400, 400)
	t.Logf("%d messages sent", sent)

	a := action{"kind": "placement.rebalance", "rate": 50 << 20, "criteria": []map[string]any{
		{"name": "produced", "tolerance": 0.1}, {"name": "disk", "tolerance": 0.1}, {"name": "replicas", "tolerance": 0.1},
	}}
	var view struct {
		Partitions int `json:"partitions"`
		Criteria   []struct {
			Name      string  `json:"name"`
			Tolerance float64 `json:"tolerance"`
			Before    float64 `json:"before"`
			After     float64 `json:"after"`
		} `json:"criteria"`
		Moves []placement.Move `json:"moves"`
	}
	p := c.plan(a)
	if err := json.Unmarshal(p.After, &view); err != nil {
		t.Fatal(err)
	}
	for _, n := range p.Warnings {
		if n.Code == "throughput_unknown" {
			t.Fatalf("no rate known after six minutes of traffic: %+v", p.Warnings)
		}
	}
	if len(view.Criteria) != 3 || view.Criteria[0].Name != "produced" {
		t.Fatalf("criteria: %+v", view.Criteria)
	}
	rate, disk, count := view.Criteria[0], view.Criteria[1], view.Criteria[2]
	t.Logf("%d partitions, produced %.1f → %.1f %%, disk %.1f → %.1f %%, replicas %.1f → %.1f %%", view.Partitions, rate.Before, rate.After, disk.Before, disk.After, count.Before, count.After)
	if rate.Before > rate.Tolerance && rate.After >= rate.Before {
		t.Errorf("produced rate from %.1f to %.1f %%", rate.Before, rate.After)
	}
	if disk.After > max(disk.Before, disk.Tolerance) || count.After > max(count.Before, count.Tolerance) {
		t.Errorf("disk %.1f → %.1f %%, replicas %.1f → %.1f %%", disk.Before, disk.After, count.Before, count.After)
	}
	if !slices.ContainsFunc(view.Moves, func(m placement.Move) bool { return m.Topic == topic }) {
		t.Errorf("nothing of %s moves: %+v", topic, view.Moves)
	}

	// Applied: the lists of the plan run are those of the Kafka tools.
	id, run := c.startMoves(a)
	for _, m := range run.Moves {
		if !keepsTheRule(m.To) {
			t.Errorf("%s/%d: %v breaks the rule", m.Topic, m.Partition, m.To)
		}
	}
	if j := c.waitJob(id, 10*time.Minute); j.State != store.MoveDone || j.Counts[store.ItemFailed] != 0 {
		t.Fatalf("job: %+v", j)
	}
	parts, _ := describe(t)
	for _, m := range run.Moves {
		if x := partitionOf(t, parts, m.Topic, m.Partition); !slices.Equal(x.replicas, m.To) || !keepsTheRule(x.replicas) {
			t.Errorf("%s/%d: %v, the plan said %v", m.Topic, m.Partition, x.replicas, m.To)
		}
	}
	t.Logf("%d partitions moved, %d checked against kafka-topics.sh", run.Partitions, len(run.Moves))
}
