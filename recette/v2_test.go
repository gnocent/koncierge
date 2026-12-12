//go:build bench

package recette

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clusters"
	"koncierge/internal/diag"
	"koncierge/internal/store"
)

const memoTopic = "memo-test"

// TestTail is criterion 4 of the v2: what is produced on a real Kafka reaches
// a tail within 2 s, with the content the Kafka tools read.
func TestTail(t *testing.T) {
	const topic = "tail-test"
	s := start(t, "auth:\n  mode: none\n", fastCluster("banc"))
	c := s.client()
	t.Cleanup(func() { tool(t, "kafka-topics.sh", "--delete", "--topic", topic) })
	tool(t, "kafka-topics.sh", "--create", "--topic", topic, "--partitions", "3", "--replication-factor", "3", "--if-not-exists")
	waitFor(t, "the topic", 30*time.Second, func() bool { return c.get("/api/v1/clusters/banc/topics/"+topic, nil) == 200 })

	resp, err := http.Get("http://" + s.addr + "/api/v1/clusters/banc/topics/" + topic + "/tail")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("tail: %d", resp.StatusCode)
	}
	time.Sleep(3 * time.Second) // the consumer of the tail reaches the end of the log

	stamp := strconv.FormatInt(time.Now().UnixNano(), 36)
	want := map[string]string{}
	var lines []string
	for i := range 5 {
		k, v := fmt.Sprintf("k%d-%s", i, stamp), fmt.Sprintf("value %d of %s", i, stamp)
		want[k] = v
		lines = append(lines, k+":"+v)
	}
	// The reader runs first: the delay read is the one of the tail, not the
	// time the producer takes to end.
	got := map[string]string{}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for len(got) < len(want) && sc.Scan() {
			line, ok := strings.CutPrefix(sc.Text(), "data: ")
			if !ok || !strings.Contains(line, stamp) {
				continue
			}
			var m struct {
				Timestamp int64 `json:"timestamp"`
				Key       struct {
					Text string `json:"text"`
				} `json:"key"`
				Value struct {
					Text string `json:"text"`
				} `json:"value"`
			}
			if err := json.Unmarshal([]byte(line), &m); err != nil {
				t.Errorf("message: %v", err)
				return
			}
			if d := time.Since(time.UnixMilli(m.Timestamp)); d > 2*time.Second {
				t.Errorf("seen %s after it was written", d)
			}
			got[m.Key.Text] = m.Value.Text
		}
	}()
	produce := exec.Command("docker", "exec", "-i", "-e", "JMX_PORT=", "-e", "KAFKA_JMX_PORT=", "kafka-a-1", "/opt/kafka/bin/kafka-console-producer.sh",
		"--bootstrap-server", "kafka-a:9092", "--topic", topic, "--property", "parse.key=true", "--property", "key.separator=:")
	produce.Stdin = strings.NewReader(strings.Join(lines, "\n") + "\n")
	if out, err := produce.CombinedOutput(); err != nil {
		t.Fatalf("producer: %v\n%s", err, out)
	}
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatalf("seen %d of %d", len(got), len(want))
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %q, want %q", k, got[k], v)
		}
	}
	// The same messages through the Kafka tools.
	out := mustTool(t, "kafka-console-consumer.sh", "--topic", topic, "--from-beginning", "--property", "print.key=true", "--property", "key.separator=:", "--max-messages", "5", "--timeout-ms", "15000")
	for k, v := range want {
		if !strings.Contains(out, k+":"+v) {
			t.Errorf("the tools did not read %s:%s in\n%s", k, v, out)
		}
	}
}

// TestConsumerProtocol is the last part of criterion 2 of the v2: a consumer of
// the new protocol (KIP-848) shows its members, and is not taken for stopped.
func TestConsumerProtocol(t *testing.T) {
	const group = "kip-848-test"
	s := start(t, "auth:\n  mode: none\n", fastCluster("banc"))
	c := s.client()
	done := make(chan struct{})
	go func() {
		defer close(done)
		// The traffic never stops: a consumer left to itself would not either.
		exec.Command("docker", "exec", "-e", "JMX_PORT=", "-e", "KAFKA_JMX_PORT=", "kafka-a-1", "timeout", "40", "/opt/kafka/bin/kafka-console-consumer.sh",
			"--bootstrap-server", "kafka-a:9092", "--topic", "clickstream", "--group", group, "--consumer-property", "group.protocol=consumer").Run()
	}()
	// The group stays on the bench otherwise, and the home screen rightly
	// reports it stopped.
	t.Cleanup(func() {
		<-done
		tool(t, "kafka-consumer-groups.sh", "--delete", "--group", group)
	})

	var out struct {
		Summary struct {
			Type    string `json:"type"`
			Members int    `json:"members"`
		} `json:"summary"`
		Group struct {
			Members []struct {
				ID       string             `json:"id"`
				Assigned map[string][]int32 `json:"assigned"`
			} `json:"members"`
		} `json:"group"`
	}
	waitFor(t, "the member of the consumer group", 40*time.Second, func() bool {
		return c.get("/api/v1/clusters/banc/groups/"+group, &out) == 200 && out.Summary.Members == 1
	})
	if out.Summary.Type != "consumer" || len(out.Group.Members[0].Assigned["clickstream"]) != 12 {
		t.Errorf("group: %+v", out)
	}
	time.Sleep(4 * time.Second)
	var issues issuesOut
	if status := c.get("/api/v1/clusters/banc/issues", &issues); status != 200 {
		t.Fatalf("issues: %d", status)
	}
	if itemSet(issues.of(diag.KindStoppedWithLag))[group] {
		t.Errorf("taken for stopped: %+v", issues.of(diag.KindStoppedWithLag))
	}
}

// waitEvent waits for an event of that type on that subject since from, whose
// details hold each of the given texts.
func waitEvent(t *testing.T, c *client, typ, subject string, from time.Time, details ...string) store.Event {
	t.Helper()
	var found store.Event
	waitFor(t, typ+" "+subject, 30*time.Second, func() bool {
		var out struct {
			Items []store.Event `json:"items"`
		}
		path := fmt.Sprintf("/api/v1/clusters/banc/events?from=%d&to=%d&types=%s", from.UnixMilli(), time.Now().UnixMilli(), typ)
		if c.get(path, &out) != 200 {
			return false
		}
		for _, e := range out.Items {
			if e.Subject == subject && !slices.ContainsFunc(details, func(d string) bool { return !strings.Contains(string(e.Details), d) }) {
				found = e
				return true
			}
		}
		return false
	})
	return found
}

func sameBrokers(a, b []int32) bool {
	x, y := slices.Clone(a), slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}

func hasBroker(s []int32, id int32) bool { return slices.Contains(s, id) }

// TestMemory is criterion 1 of the v2: a host stopped, a reassignment, a
// configuration, a topic created then deleted, read back through the journal,
// the chronology and the comparison, against what the Kafka tools said.
func TestMemory(t *testing.T) {
	s := start(t, "auth:\n  mode: none\n", fastCluster("banc"))
	c := s.client()
	containers := []string{"kafka-b-1", "kafka-b-2", "kafka-b-3", "kafka-b-4"}
	t.Cleanup(func() {
		exec.Command("docker", append([]string{"start"}, containers...)...).Run()
		tool(t, "kafka-topics.sh", "--delete", "--topic", memoTopic)
		// Host b comes back without its leaders: give them back, or the
		// rebalance of the controller moves them under the next test.
		tool(t, "kafka-leader-election.sh", "--election-type", "preferred", "--all-topic-partitions")
	})

	var sum summary
	waitFor(t, "the first reading", 30*time.Second, func() bool {
		return c.get("/api/v1/clusters/banc/summary", &sum) == 200 && sum.Counts.Brokers == 12 && sum.Counts.UnderReplicated == 0
	})
	begin := time.Now()

	// A topic, its configuration, a replica moved.
	created := time.Now()
	mustTool(t, "kafka-topics.sh", "--create", "--topic", memoTopic, "--replica-assignment", "1:5:9,2:6:10,3:7:11")
	ev := waitEvent(t, c, "topic_created", memoTopic, begin)
	if ev.TsHi < created.UnixMilli() {
		t.Errorf("created before the command: %+v", ev)
	}
	// A value of its own: the bench keeps its state, and on Kafka 4.4 a topic
	// created again finds the configuration of the one deleted.
	retention := fmt.Sprintf("retention.ms=%d", 3_600_000+time.Now().Unix()%3_600_000)
	mustTool(t, "kafka-configs.sh", "--alter", "--entity-type", "topics", "--entity-name", memoTopic, "--add-config", retention)
	// The configurations are read at a long pace: the button that reads them now.
	if status, body := c.do("POST", "/api/v1/clusters/banc/refresh", nil); status != 200 {
		t.Fatalf("refresh: %d %s", status, body)
	}
	ev = waitEvent(t, c, "topic_config_changed", memoTopic, begin)
	if !strings.Contains(string(ev.Details), "retention.ms") {
		t.Errorf("configuration: %s", ev.Details)
	}
	plan := fmt.Sprintf(`{"version":1,"partitions":[{"topic":"%s","partition":0,"replicas":[2,5,9]}]}`, memoTopic)
	reassigned := time.Now()
	time.Sleep(3 * time.Second)
	out, err := exec.Command("docker", "exec", "-e", "JMX_PORT=", "-e", "KAFKA_JMX_PORT=", "kafka-a-1", "sh", "-c",
		"echo '"+plan+"' > /tmp/memo.json && /opt/kafka/bin/kafka-reassign-partitions.sh --bootstrap-server kafka-a:9092 --execute --reassignment-json-file /tmp/memo.json").CombinedOutput()
	if err != nil {
		t.Fatalf("reassignment: %v\n%s", err, out)
	}
	// A capture may see the moving state first: [2,5,9,1], then the last one.
	moved := waitEvent(t, c, "replicas_changed", memoTopic+"/0", begin, `"to":[2,5,9]`)

	// The cluster at rest, as the tools see it, then without host b. Earlier
	// runs may have left every leader elsewhere.
	tool(t, "kafka-leader-election.sh", "--election-type", "preferred", "--all-topic-partitions")
	waitFor(t, "the cluster at rest", 30*time.Second, func() bool {
		return c.get("/api/v1/clusters/banc/summary", &sum) == 200 && sum.Counts.UnderReplicated == 0
	})
	calm, _ := describe(t)
	time.Sleep(3 * time.Second)
	before := time.Now()
	time.Sleep(3 * time.Second)

	docker(t, append([]string{"stop", "-t", "2"}, containers...)...)
	var issues issuesOut
	waitFor(t, "the machine to be lost", 60*time.Second, func() bool {
		return c.get("/api/v1/clusters/banc/issues", &issues) == 200 && issues.of(diag.KindMachineLost) != nil
	})
	time.Sleep(6 * time.Second)
	lost, _ := describe(t)
	time.Sleep(3 * time.Second)
	during := time.Now()
	time.Sleep(3 * time.Second)

	docker(t, append([]string{"start"}, containers...)...)
	waitFor(t, "the machine to come back", 120*time.Second, func() bool {
		return c.get("/api/v1/clusters/banc/summary", &sum) == 200 && sum.Counts.Brokers == 12 && sum.Counts.UnderReplicated == 0
	})
	mustTool(t, "kafka-topics.sh", "--delete", "--topic", memoTopic)
	waitEvent(t, c, "topic_deleted", memoTopic, begin)
	end := time.Now()

	// The journal: exactly these objects.
	seen := map[string][]string{}
	var cursor string
	for {
		var page struct {
			Items []store.Event `json:"items"`
			Next  string        `json:"next"`
		}
		path := fmt.Sprintf("/api/v1/clusters/banc/events?from=%d&to=%d&limit=5000&before=%s", begin.UnixMilli(), end.UnixMilli(), cursor)
		if status := c.get(path, &page); status != 200 {
			t.Fatalf("events: %d", status)
		}
		for _, e := range page.Items {
			seen[e.Type] = append(seen[e.Type], e.Subject)
		}
		if page.Next == "" {
			break
		}
		cursor = page.Next
	}
	for typ, want := range map[string][]string{
		"broker_left": {"5", "6", "7", "8"}, "broker_joined": {"5", "6", "7", "8"},
		"topic_created": {memoTopic}, "topic_deleted": {memoTopic}, "topic_config_changed": {memoTopic},
	} {
		got := slices.Clone(seen[typ])
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", typ, got, want)
		}
	}
	if len(seen["leader_changed"]) == 0 || len(seen["isr_shrunk"]) == 0 || len(seen["isr_expanded"]) == 0 {
		t.Errorf("partitions: %d leaders, %d shrunk, %d expanded", len(seen["leader_changed"]), len(seen["isr_shrunk"]), len(seen["isr_expanded"]))
	}
	known := []string{"broker_left", "broker_joined", "topic_created", "topic_deleted", "topic_config_changed", "leader_changed", "isr_shrunk", "isr_expanded",
		"replicas_changed", "reassignment_started", "reassignment_finished", "partition_offline", "partition_online", "quorum_leader_changed",
		"group_created", "group_state_changed", "group_members_changed", "capture_partial", // the consumers of a new bench start after the first capture
		"group_deleted"}
	for typ := range seen {
		if !slices.Contains(known, typ) {
			t.Errorf("an event not asked for: %s %v", typ, seen[typ])
		}
	}
	// The console tools leave a group without offsets, and Kafka drops it at its
	// next sweep, in the middle of any test. No other group goes away here.
	for _, g := range seen["group_deleted"] {
		if !strings.HasPrefix(g, "console-consumer-") {
			t.Errorf("a group deleted: %s", g)
		}
	}

	// The chronology of a partition its leader left: the states the tools read.
	var was, then *oraclePartition
	for i := range calm {
		if calm[i].leader >= 5 && calm[i].leader <= 8 {
			was = &calm[i]
			break
		}
	}
	if was == nil {
		t.Fatal("no partition led from host b")
	}
	for i := range lost {
		if lost[i].topic == was.topic && lost[i].partition == was.partition {
			then = &lost[i]
		}
	}
	var states struct {
		Items []store.PartitionState `json:"items"`
	}
	path := fmt.Sprintf("/api/v1/clusters/banc/topics/%s/partitions/%d/history?from=%d&to=%d", was.topic, was.partition, before.UnixMilli(), end.UnixMilli())
	if status := c.get(path, &states); status != 200 {
		t.Fatalf("history: %d", status)
	}
	at := func(ms int64) *store.PartitionState {
		var out *store.PartitionState
		for i := range states.Items {
			if states.Items[i].From <= ms {
				out = &states.Items[i]
			}
		}
		return out
	}
	first, gone, last := at(before.UnixMilli()), at(during.UnixMilli()), &states.Items[len(states.Items)-1]
	if first == nil || int(first.Leader) != was.leader || !sameBrokers(first.ISR, was.isr) || !sameBrokers(first.Replicas, was.replicas) {
		t.Errorf("before: %+v, the tools said %+v", first, was)
	}
	if gone == nil || int(gone.Leader) != then.leader || !sameBrokers(gone.ISR, then.isr) {
		t.Errorf("during: %+v, the tools said %+v", gone, then)
	}
	if len(last.ISR) != len(was.replicas) || last.To != 0 {
		t.Errorf("after: %+v", last)
	}

	// The comparison: the replicas of the brokers gone, as the tools counted them.
	var d clusters.TopologyDiff
	if status := c.get(fmt.Sprintf("/api/v1/clusters/banc/diff?from=%d&to=%d", before.UnixMilli(), during.UnixMilli()), &d); status != 200 {
		t.Fatalf("diff: %d", status)
	}
	if d.BrokersLeft.Total != 4 || len(d.Losses) != 4 {
		t.Fatalf("diff: %+v", d.BrokersLeft)
	}
	for _, l := range d.Losses {
		replicas, leaders := 0, 0
		for _, p := range calm {
			if hasBroker(p.replicas, l.ID) {
				replicas++
			}
			if p.leader == int(l.ID) {
				leaders++
			}
		}
		if l.Replicas != replicas || l.Leaders != leaders {
			t.Errorf("broker %d: %d replicas, %d leaders; the tools said %d, %d", l.ID, l.Replicas, l.Leaders, replicas, leaders)
		}
	}
	changed, isrs := 0, 0
	for _, p := range calm {
		for _, q := range lost {
			if p.topic == q.topic && p.partition == q.partition {
				if p.leader != q.leader {
					changed++
				}
				if !sameBrokers(p.isr, q.isr) {
					isrs++
				}
			}
		}
	}
	if d.Leaders != changed || d.ISRs != isrs {
		t.Errorf("diff: %d leaders, %d ISR; the tools said %d, %d", d.Leaders, d.ISRs, changed, isrs)
	}

	// Before the reassignment, after it: the replica moved from 1 to 2.
	if status := c.get(fmt.Sprintf("/api/v1/clusters/banc/diff?from=%d&to=%d", reassigned.UnixMilli(), moved.TsHi), &d); status != 200 {
		t.Fatalf("diff: %d", status)
	}
	if !slices.Contains(d.Moves, clusters.DiffMove{From: 1, To: 2, Count: 1}) {
		t.Errorf("moves: %+v", d.Moves)
	}
	t.Log("journal over the test: " + strconv.Itoa(len(seen)) + " types")
}
