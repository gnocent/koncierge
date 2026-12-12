//go:build bench

package recette

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/placement"
	"koncierge/internal/store"
)

// spreadOfLeaders gives the spread of the leaders that kafka-topics.sh reads,
// over the 12 brokers of the bench, of a topic or of the whole cluster.
func spreadOfLeaders(parts []oraclePartition, topic string) float64 {
	at := map[int]int{}
	for _, p := range parts {
		if topic == "" || p.topic == topic {
			at[p.leader]++
		}
	}
	var counts []int
	for id := 1; id <= 12; id++ {
		counts = append(counts, at[id])
	}
	return placement.Spread(counts)
}

// balanceLeaders previews a balance of the leaders, checks that it changes
// orders only, runs its job to the end, and checks with kafka-topics.sh the
// same replica sets in the order planned, each led by its first replica.
func balanceLeaders(t *testing.T, c *client, a action) planView {
	t.Helper()
	before, _ := describe(t)
	p := c.plan(a)
	var spread struct {
		Spread struct {
			After float64 `json:"after"`
		} `json:"leader_spread"`
	}
	if err := json.Unmarshal(p.After, &spread); err != nil {
		t.Fatal(err)
	}
	id, view := c.startMoves(a)
	if view.Partitions == 0 || view.Bytes != 0 {
		t.Fatalf("plan: %d partitions, %d bytes", view.Partitions, view.Bytes)
	}
	for _, m := range view.Moves {
		if !slices.Equal(slices.Sorted(slices.Values(m.From)), slices.Sorted(slices.Values(m.To))) || m.Bytes != 0 {
			t.Errorf("%s/%d: %v to %v, %d bytes", m.Topic, m.Partition, m.From, m.To, m.Bytes)
		}
	}
	if j := c.waitJob(id, 5*time.Minute); j.State != store.MoveDone || j.Counts[store.ItemFailed] != 0 {
		t.Fatalf("job: %+v", j)
	}
	parts, _ := describe(t)
	for _, x := range parts {
		was := partitionOf(t, before, x.topic, int32(x.partition))
		if !slices.Equal(slices.Sorted(slices.Values(x.replicas)), slices.Sorted(slices.Values(was.replicas))) {
			t.Errorf("%s/%d: %v, was %v: the set changed", x.topic, x.partition, x.replicas, was.replicas)
		}
	}
	for _, m := range view.Moves {
		if x := partitionOf(t, parts, m.Topic, m.Partition); !slices.Equal(x.replicas, m.To) || int32(x.leader) != m.To[0] {
			t.Errorf("%s/%d: %v led by %d, the preview said %v", m.Topic, m.Partition, x.replicas, x.leader, m.To)
		}
	}
	t.Logf("%v: %d reordered, spread planned %.1f %%", a, view.Partitions, spread.Spread.After)
	return view
}

// TestRealLeaders is the balance of the leaders of criterion 5 of the v4 on the
// bench, against kafka-topics.sh: a topic led by rack a alone, then the whole
// cluster, are balanced by orders alone; the sets stay, nothing is copied, and
// the leaders end within 10 %.
func TestRealLeaders(t *testing.T) {
	const topic = "leaders-test"
	keepBench(t)
	// Twelve partitions, a copy in each rack, the copy of rack a first.
	var list []string
	for p := range 12 {
		list = append(list, fmt.Sprintf("%d:%d:%d", 1+p%4, 5+(p+p/4)%4, 9+(p+2*(p/4))%4))
	}
	mustTool(t, "kafka-topics.sh", "--create", "--topic", topic, "--replica-assignment", strings.Join(list, ","))
	t.Cleanup(func() { tool(t, "kafka-topics.sh", "--delete", "--topic", topic) })
	s := start(t, "auth:\n  mode: none\n", openBench())
	c := s.client()
	waitFor(t, "the topic", 30*time.Second, func() bool { return c.get("/api/v1/clusters/banc/topics/"+topic, nil) == 200 })
	parts, _ := describe(t)
	if got := spreadOfLeaders(parts, topic); got < 1 {
		t.Fatalf("the topic is led evenly already: %.2f", got)
	}

	balanceLeaders(t, c, action{"kind": "placement.leaders", "topic": topic, "balance": true})
	parts, _ = describe(t)
	if got := spreadOfLeaders(parts, topic); got > 0.10 {
		t.Errorf("topic: spread %.3f after the balance", got)
	}

	// The whole cluster, unless the plan says the replicas do not allow 10 %.
	a := action{"kind": "placement.leaders", "balance": true}
	p := c.plan(a)
	if p.blockedBy("no_change") {
		t.Logf("the cluster is balanced already")
		return
	}
	uneven := slices.ContainsFunc(p.Warnings, func(n actionNote) bool { return n.Code == "leaders_uneven" })
	balanceLeaders(t, c, a)
	parts, _ = describe(t)
	if got := spreadOfLeaders(parts, ""); got > 0.10 && !uneven {
		t.Errorf("cluster: spread %.3f after the balance", got)
	}
	if p := c.plan(a); !p.blockedBy("no_change") {
		t.Errorf("balanced, and yet: %+v", p.Blockers)
	}
}

// hostsOfTheTest splits the hosts of the bench unevenly: rack a on one host,
// racks b and c on a host per broker.
var hostsOfTheTest = map[int32]string{1: "a", 2: "a", 3: "a", 4: "a", 5: "b5", 6: "b6", 7: "b7", 8: "b8", 9: "c9", 10: "c10", 11: "c11", 12: "c12"}

// keepsBoth is the rule written again for the bench as the test splits it: at
// most share(racks) copies in a rack, every rack reached, then in each rack at
// most share(its hosts) of its copies on a host, every host it can reach.
func keepsBoth(replicas []int32) bool {
	share := func(sizes []int, n int) int {
		for most := 1; ; most++ {
			held := 0
			for _, s := range sizes {
				held += min(most, s)
			}
			if held >= n || most >= n {
				return most
			}
		}
	}
	inRack, onHost := map[int32]int{}, map[string]int{}
	for _, id := range replicas {
		inRack[rackOf(id)]++
		onHost[hostsOfTheTest[id]]++
	}
	if len(inRack) < min(len(replicas), 3) {
		return false
	}
	for rack, held := range inRack {
		if held > share([]int{4, 4, 4}, len(replicas)) {
			return false
		}
		sizes := map[string]int{}
		for id := rack*4 + 1; id <= rack*4+4; id++ {
			sizes[hostsOfTheTest[id]]++
		}
		var list []int
		reached := 0
		for host, size := range sizes {
			list = append(list, size)
			if onHost[host] > 0 {
				reached++
			}
		}
		for host := range sizes {
			if onHost[host] > share(list, held) {
				return false
			}
		}
		if reached < min(held, len(sizes)) {
			return false
		}
	}
	return true
}

// TestRealHostsInRacks is the rule of the hosts within each rack of criterion 5
// of the v4 on the bench: with rack a on one host and the others on a host per
// broker, a factor of 6 puts two copies in each rack, both on the one host of a,
// which a rule of the hosts over the whole cluster refused; kafka-topics.sh
// reads the lists of the plan, and they keep the rule.
func TestRealHostsInRacks(t *testing.T) {
	const topic = "hosts-test"
	keepBench(t)
	mustTool(t, "kafka-topics.sh", "--create", "--topic", topic, "--replica-assignment", "1:5:9,2:6:10")
	t.Cleanup(func() { tool(t, "kafka-topics.sh", "--delete", "--topic", topic) })
	var hosts []string
	for id := int32(1); id <= 12; id++ {
		hosts = append(hosts, fmt.Sprintf("%d: %s", id, hostsOfTheTest[id]))
	}
	cluster := fmt.Sprintf("  - id: banc\n    name: Banc\n    bootstrap: [%s]\n    hosts:\n      map: {%s}\n    collect: {topology_interval: 2s, offsets_interval: 2s}\n    actions: {enabled: true}\n", bootstrap, strings.Join(hosts, ", "))
	s := start(t, "auth:\n  mode: none\n", cluster)
	c := s.client()
	waitFor(t, "the topic", 30*time.Second, func() bool { return c.get("/api/v1/clusters/banc/topics/"+topic, nil) == 200 })

	// A rebalance on this split, planned only: every list keeps the rule.
	for _, m := range c.plan(action{"kind": "placement.rebalance"}).view(t).Moves {
		if !keepsBoth(m.To) {
			t.Errorf("rebalance: %s/%d to %v", m.Topic, m.Partition, m.To)
		}
	}

	id, view := c.startMoves(action{"kind": "placement.replication", "topic": topic, "replication": 6})
	if view.Partitions != 2 {
		t.Fatalf("plan: %+v", view)
	}
	if j := c.waitJob(id, 5*time.Minute); j.State != store.MoveDone || j.Counts[store.ItemFailed] != 0 {
		t.Fatalf("job: %+v", j)
	}
	parts, _ := describe(t)
	for _, m := range view.Moves {
		x := partitionOf(t, parts, m.Topic, m.Partition)
		if !slices.Equal(x.replicas, m.To) || len(x.replicas) != 6 || !keepsBoth(x.replicas) {
			t.Errorf("%s/%d: %v, the preview said %v", m.Topic, m.Partition, x.replicas, m.To)
		}
		onA := 0
		for _, r := range x.replicas {
			if rackOf(r) == 0 {
				onA++
			}
		}
		if onA != 2 {
			t.Errorf("%s/%d: %d copies on the one host of rack a: %v", m.Topic, m.Partition, onA, x.replicas)
		}
	}
}
