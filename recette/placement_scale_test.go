//go:build bench

package recette

import (
	"context"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

// TestRealPlacement is criterion 8 of the v3: on a real Kafka with many
// partitions, what a preview costs, what a job costs the cluster and the capture,
// and how fast it goes. The partitions are empty: the moves measure the
// orders given, not a copy. recette/pass-placement.sh gives the night run.
func TestRealPlacement(t *testing.T) {
	if os.Getenv("KONCIERGE_SCALE_PLACEMENT") == "" {
		t.Skip("KONCIERGE_SCALE_PLACEMENT not set")
	}
	topics, err := strconv.Atoi(env("KONCIERGE_SCALE_TOPICS", "2500"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	cl, err := kgo.NewClient(kgo.SeedBrokers(strings.Split(bootstrap, ",")...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	adm := kadm.NewClient(cl)
	scaleClean(t, adm)
	t.Cleanup(func() { scaleClean(t, adm) })

	begin := time.Now()
	names := make([]string, 0, topics)
	for i := range topics {
		names = append(names, scaleTopic(i))
	}
	for part := range slices.Chunk(names, 100) {
		if err := scaleCreate(t, ctx, adm, part); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("%d partitions created in %s", topics*scalePartitions, time.Since(begin).Round(time.Second))
	// A new partition starts with every replica in sync: the ones that cannot follow leave only later, on brokers
	// that work at their limit, and the cluster would look at rest while it still changes (plan_stale).
	if os.Getenv("KONCIERGE_SCALE_SETTLE") != "" {
		heavySettle(t, ctx, adm, time.Hour)
	}

	s := start(t, "auth:\n  mode: none\n", benchCluster("banc")+"    actions: {enabled: true}\n")
	c := s.client()
	var sum struct {
		Counts struct {
			Partitions      int `json:"partitions"`
			UnderReplicated int `json:"under_replicated"`
		} `json:"counts"`
		Collection struct {
			Topology int64 `json:"topology_ms"`
			Offsets  int64 `json:"offsets_ms"`
		} `json:"collection"`
	}
	// Created in a minute or two, the replicas take much longer to settle, and a job
	// rightly stops on a cluster that has not.
	waitFor(t, "a cluster at rest", time.Hour, func() bool {
		return c.get("/api/v1/clusters/banc/summary", &sum) == 200 && sum.Counts.Partitions >= topics*scalePartitions && sum.Counts.UnderReplicated == 0
	})
	t.Logf("at rest after %s", time.Since(begin).Round(time.Second))
	sample := func(d time.Duration) (topology, offsets []int64) {
		deadline := time.Now().Add(d)
		for time.Now().Before(deadline) {
			time.Sleep(5 * time.Second)
			if c.get("/api/v1/clusters/banc/summary", &sum) == 200 {
				topology = append(topology, sum.Collection.Topology)
				offsets = append(offsets, sum.Collection.Offsets)
			}
		}
		return topology, offsets
	}
	calmT, calmO := sample(2 * time.Minute)
	t.Logf("at rest: capture median %d ms, worst %d ms; offsets median %d ms, worst %d ms", median(calmT), slices.Max(calmT), median(calmO), slices.Max(calmO))

	// In this order: a preview replaces the plan kept for its execution.
	var other actionPlan
	rebalance, rebalanceMax := timed(3, func() { other = c.plan(action{"kind": "placement.rebalance"}) })
	t.Logf("preview of a rebalance: %d partitions, %s (worst %s), blockers %v", other.view(t).Partitions, rebalance, rebalanceMax, other.Blockers)
	drain := action{"kind": "placement.drain", "broker": 12}
	var plan actionPlan
	preview, previewMax := timed(3, func() { plan = c.plan(drain) })
	view := plan.view(t)
	t.Logf("preview of a drain: %d partitions, %s (worst %s), blockers %v", view.Partitions, preview, previewMax, plan.Blockers)
	if len(plan.Blockers) != 0 {
		t.Fatalf("blocked: %+v", plan.Blockers)
	}

	started := time.Now()
	status, body := c.execute(drain, plan, plan.Confirm)
	if status != 200 {
		t.Fatalf("execute: %d %s", status, body)
	}
	t.Logf("execution, up to the job recorded: %s", time.Since(started).Round(time.Millisecond))
	var jobs struct {
		Items []struct {
			ID int64 `json:"id"`
		} `json:"items"`
	}
	if c.get(movesURL, &jobs) != 200 || len(jobs.Items) == 0 {
		t.Fatal("no job")
	}
	id := jobs.Items[0].ID
	busyT, busyO := sample(10 * time.Minute)
	j := c.job(id)
	done := j.Counts["done"]
	t.Logf("in 10 min: %d done, %d moving, %d failed of %d; capture median %d ms, worst %d ms; offsets median %d ms, worst %d ms; state %s %s",
		done, j.Counts["moving"], j.Counts["failed"], view.Partitions, median(busyT), slices.Max(busyT), median(busyO), slices.Max(busyO), j.State, j.Reason)
	if done == 0 {
		t.Error("nothing moved")
	}

	cancelled := time.Now()
	c.jobCommand(id, "cancel")
	j = c.waitJob(id, 5*time.Minute)
	t.Logf("cancelled in %s: %+v", time.Since(cancelled).Round(time.Second), j.Counts)
	if j.State != "cancelled" {
		t.Errorf("job: %+v", j)
	}
	waitFor(t, "the end of the moves", 5*time.Minute, func() bool { return !moving(t) })
	if left := mustTool(t, "kafka-configs.sh", "--describe", "--entity-type", "brokers", "--entity-name", "12"); strings.Contains(left, "throttled") {
		t.Errorf("throttle left: %s", left)
	}
	// A job costs the capture nothing it can see.
	if median(busyT) > max(30_000, 2*median(calmT)) || slices.Max(busyO) > max(15_000, 2*slices.Max(calmO)) {
		t.Errorf("the job weighs on the capture: %d ms, offsets %d ms", median(busyT), slices.Max(busyO))
	}
}
