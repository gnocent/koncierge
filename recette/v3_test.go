//go:build bench

package recette

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"koncierge/internal/placement"
	"koncierge/internal/store"
)

const movesURL = "/api/v1/clusters/banc/moves"

// openBench is the bench cluster open to actions.
func openBench() string { return fastCluster("banc") + "    actions: {enabled: true}\n" }

type planView struct {
	Partitions int                       `json:"partitions"`
	Bytes      int64                     `json:"bytes"`
	Brokers    []placement.BrokerBalance `json:"brokers"`
	Moves      []placement.Move          `json:"moves"`
}

func (p actionPlan) view(t *testing.T) planView {
	t.Helper()
	var v planView
	if err := json.Unmarshal(p.After, &v); err != nil {
		t.Fatalf("view: %v: %s", err, p.After)
	}
	return v
}

// startMoves previews an action, runs it and gives its job.
func (c *client) startMoves(a action) (int64, planView) {
	c.t.Helper()
	p := c.plan(a)
	if len(p.Blockers) != 0 {
		c.t.Fatalf("%v blocked: %+v", a["kind"], p.Blockers)
	}
	status, b := c.execute(a, p, p.Confirm)
	if status != 200 {
		c.t.Fatalf("execute %v: %d %s", a["kind"], status, b)
	}
	var res struct {
		Result struct {
			Job int64 `json:"job"`
		} `json:"result"`
	}
	if err := json.Unmarshal(b, &res); err != nil || res.Result.Job == 0 {
		c.t.Fatalf("no job: %v %s", err, b)
	}
	return res.Result.Job, p.view(c.t)
}

func (c *client) job(id int64) store.MoveJob {
	c.t.Helper()
	var out struct {
		Job store.MoveJob `json:"job"`
	}
	if status := c.get(fmt.Sprintf("%s/%d", movesURL, id), &out); status != 200 {
		c.t.Fatalf("job: %d", status)
	}
	return out.Job
}

// waitJob waits until a job ends, and until the capture that follows.
func (c *client) waitJob(id int64, timeout time.Duration) store.MoveJob {
	c.t.Helper()
	var j store.MoveJob
	waitFor(c.t, "the end of the job", timeout, func() bool {
		j = c.job(id)
		return !j.Active()
	})
	return j
}

// jobCommand asks a job to pause, resume or cancel.
func (c *client) jobCommand(id int64, what string) {
	c.t.Helper()
	if status, b := c.do("POST", fmt.Sprintf("%s/%d/%s", movesURL, id, what), nil); status != 204 {
		c.t.Fatalf("%s: %d %s", what, status, b)
	}
}

// keepBench puts the replicas back at the end of a test, as they were at its
// start: the bench outlives the recette, and its first steps count on them.
func keepBench(t *testing.T) {
	t.Helper()
	before, _ := describe(t)
	t.Cleanup(func() {
		now, _ := describe(t)
		var moved []string
		for _, p := range now {
			i := slices.IndexFunc(before, func(o oraclePartition) bool { return o.topic == p.topic && o.partition == p.partition })
			if i < 0 || slices.Equal(before[i].replicas, p.replicas) {
				continue
			}
			list, _ := json.Marshal(before[i].replicas)
			moved = append(moved, fmt.Sprintf(`{"topic":"%s","partition":%d,"replicas":%s}`, p.topic, p.partition, list))
		}
		if t.Failed() {
			for id := range 12 {
				exec.Command("docker", "exec", "-e", "JMX_PORT=", "-e", "KAFKA_JMX_PORT=", "kafka-a-1", "/opt/kafka/bin/kafka-configs.sh", "--bootstrap-server", "kafka-a:9092",
					"--alter", "--entity-type", "brokers", "--entity-name", strconv.Itoa(id+1), "--delete-config", "leader.replication.throttled.rate,follower.replication.throttled.rate").Run()
			}
		}
		if len(moved) > 0 {
			// Refused while a broker named is still coming back.
			plan := `{"version":1,"partitions":[` + strings.Join(moved, ",") + `]}`
			waitFor(t, "the brokers back", 2*time.Minute, func() bool { return reassign(plan) == nil })
		}
		waitFor(t, "the replicas back", 3*time.Minute, func() bool { return !moving(t) })
		tool(t, "kafka-leader-election.sh", "--election-type", "preferred", "--all-topic-partitions")
	})
}

func reassignTool(args ...string) ([]byte, error) {
	base := []string{"exec", "-e", "JMX_PORT=", "-e", "KAFKA_JMX_PORT=", "kafka-a-1", "/opt/kafka/bin/kafka-reassign-partitions.sh", "--bootstrap-server", "kafka-a:9092"}
	return exec.Command("docker", append(base, args...)...).CombinedOutput()
}

func reassign(plan string) error {
	out, err := exec.Command("docker", "exec", "-e", "JMX_PORT=", "-e", "KAFKA_JMX_PORT=", "kafka-a-1", "sh", "-c",
		"echo '"+plan+"' > /tmp/back.json && /opt/kafka/bin/kafka-reassign-partitions.sh --bootstrap-server kafka-a:9092 --execute --reassignment-json-file /tmp/back.json").CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, out)
	}
	return nil
}

// moving says that Kafka is moving something, by kafka-reassign-partitions.sh.
func moving(t *testing.T) bool {
	t.Helper()
	out, err := reassignTool("--list")
	if err != nil {
		t.Fatalf("--list: %v\n%s", err, out)
	}
	return !strings.Contains(string(out), "No partition reassignments found")
}

// throttles reads what is left of a throttle, by kafka-configs.sh.
func throttles(t *testing.T, topic string) string {
	t.Helper()
	var found []string
	for id := range 12 {
		out := mustTool(t, "kafka-configs.sh", "--describe", "--entity-type", "brokers", "--entity-name", strconv.Itoa(id+1))
		if strings.Contains(out, "throttled") {
			found = append(found, strconv.Itoa(id+1))
		}
	}
	if out := mustTool(t, "kafka-configs.sh", "--describe", "--entity-type", "topics", "--entity-name", topic); strings.Contains(out, "throttled") {
		found = append(found, topic)
	}
	return strings.Join(found, ",")
}

// partitionOf gives what the Kafka tools say of a partition.
func partitionOf(t *testing.T, parts []oraclePartition, topic string, id int32) oraclePartition {
	t.Helper()
	i := slices.IndexFunc(parts, func(p oraclePartition) bool { return p.topic == topic && p.partition == int(id) })
	if i < 0 {
		t.Fatalf("no partition %s/%d", topic, id)
	}
	return parts[i]
}

// rackOf follows the bench: 1 to 4 on a, 5 to 8 on b, 9 to 12 on c.
func rackOf(id int32) int32 { return (id - 1) / 4 }

func keepsTheRule(replicas []int32) bool {
	seen := map[int32]int{}
	for _, id := range replicas {
		seen[rackOf(id)]++
	}
	limit := (len(replicas) + 2) / 3
	for _, n := range seen {
		if n > limit {
			return false
		}
	}
	return true
}

// fill writes messages acknowledged by the ISR, and gives how many.
func fill(t *testing.T, topic string, size, records, perSecond int) int {
	t.Helper()
	out, err := exec.Command("docker", "exec", "-e", "JMX_PORT=", "-e", "KAFKA_JMX_PORT=", "kafka-a-1", "/opt/kafka/bin/kafka-producer-perf-test.sh",
		"--topic", topic, "--num-records", strconv.Itoa(records), "--record-size", strconv.Itoa(size), "--throughput", strconv.Itoa(perSecond),
		"--producer-props", "bootstrap.servers=kafka-a:9092", "acks=all", "retries=2147483647").CombinedOutput()
	if err != nil {
		t.Errorf("producer: %v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	var sent int
	fmt.Sscanf(lines[len(lines)-1], "%d records sent", &sent)
	return sent
}

// count reads a topic back: the sum of the ends, and the messages read.
func count(t *testing.T, topic string) (ends, read int) {
	t.Helper()
	for _, line := range strings.Split(strings.TrimSpace(mustTool(t, "kafka-get-offsets.sh", "--topic", topic)), "\n") {
		f := strings.Split(line, ":")
		n, _ := strconv.Atoi(f[len(f)-1])
		ends += n
	}
	out, err := exec.Command("docker", "exec", "-e", "JMX_PORT=", "-e", "KAFKA_JMX_PORT=", "kafka-a-1", "sh", "-c",
		"/opt/kafka/bin/kafka-console-consumer.sh --bootstrap-server kafka-a:9092 --topic "+topic+" --from-beginning --timeout-ms 20000 2>/dev/null | wc -l").Output()
	if err != nil {
		t.Fatalf("consumer: %v", err)
	}
	read, _ = strconv.Atoi(strings.TrimSpace(string(out)))
	return ends, read
}

// TestPlacementMove is criterion 2: a topic moved under traffic, from a
// preview to the Kafka tools, no message lost, the throttle on then off.
func TestPlacementMove(t *testing.T) {
	const topic = "move-test"
	keepBench(t)
	mustTool(t, "kafka-topics.sh", "--create", "--topic", topic, "--replica-assignment", "1:5:9,2:6:10,3:7:11,4:8:12,1:6:11,2:7:12")
	t.Cleanup(func() { tool(t, "kafka-topics.sh", "--delete", "--topic", topic) })
	s := start(t, "auth:\n  mode: none\n", openBench())
	c := s.client()
	waitFor(t, "the topic", 30*time.Second, func() bool { return c.get("/api/v1/clusters/banc/topics/"+topic, nil) == 200 })
	sent := fill(t, topic, 200, 20_000, 10_000)

	// Traffic all along: messages are acknowledged during the moves.
	done := make(chan int)
	go func() { done <- fill(t, topic, 200, 60_000, 1_500) }()
	time.Sleep(3 * time.Second)

	// The copies on 1, 5 and 9 leave; the others stay where they are.
	from := []int32{1, 5, 9}
	id, view := c.startMoves(action{"kind": "placement.move", "topic": topic, "from": from, "brokers": []int32{2, 3, 4, 6, 7, 8, 10, 11, 12}, "rate": 32 << 10})
	if view.Partitions == 0 || view.Partitions != len(view.Moves) {
		t.Fatalf("plan: %+v", view)
	}
	for _, m := range view.Moves {
		if !keepsTheRule(m.To) {
			t.Errorf("%s/%d: %v breaks the rule", m.Topic, m.Partition, m.To)
		}
		for i, b := range m.From {
			if slices.Contains(from, m.To[i]) || !slices.Contains(from, b) && m.To[i] != b {
				t.Errorf("%s/%d: from %v to %v", m.Topic, m.Partition, m.From, m.To)
			}
		}
	}
	receiver := view.Brokers[slices.IndexFunc(view.Brokers, func(b placement.BrokerBalance) bool { return b.In > 0 })].ID
	if !strings.Contains(mustTool(t, "kafka-configs.sh", "--describe", "--entity-type", "brokers", "--entity-name", strconv.Itoa(int(receiver))), "leader.replication.throttled.rate=32768") {
		t.Errorf("no throttle on broker %d, which receives", receiver)
	}
	waitFor(t, "the replicas throttled on the topic", 20*time.Second, func() bool {
		return strings.Contains(mustTool(t, "kafka-configs.sh", "--describe", "--entity-type", "topics", "--entity-name", topic), "throttled.replicas")
	})
	j := c.waitJob(id, 5*time.Minute)
	if j.State != store.MoveDone || j.Counts[store.ItemDone] != view.Partitions {
		t.Fatalf("job: %+v", j)
	}
	sent += <-done

	parts, _ := describe(t)
	for _, m := range view.Moves {
		p := partitionOf(t, parts, m.Topic, m.Partition)
		if !slices.Equal(p.replicas, m.To) {
			t.Errorf("%s/%d: %v, the preview said %v", m.Topic, m.Partition, p.replicas, m.To)
		}
		if int32(p.leader) != m.To[0] {
			t.Errorf("%s/%d led by %d, not %d", m.Topic, m.Partition, p.leader, m.To[0])
		}
	}
	if left := throttles(t, topic); left != "" {
		t.Errorf("throttle left on %s", left)
	}
	if ends, read := count(t, topic); ends != sent || read != sent {
		t.Errorf("%d acknowledged, %d in the log, %d read", sent, ends, read)
	}

	// Undone, but for the partition another tool turned since: kafka-topics.sh
	// gives the replicas of before, and no message is lost on the way back.
	touched := view.Moves[len(view.Moves)-1]
	turned := append([]int32{touched.To[1], touched.To[0]}, touched.To[2:]...)
	list, _ := json.Marshal(turned)
	if err := reassign(fmt.Sprintf(`{"version":1,"partitions":[{"topic":"%s","partition":%d,"replicas":%s}]}`, topic, touched.Partition, list)); err != nil {
		t.Fatal(err)
	}
	undo := action{"kind": "placement.undo", "job": id, "rate": 10 << 20}
	waitFor(t, "the turn seen by Koncierge", 60*time.Second, func() bool {
		return slices.Contains(c.plan(undo).Warnings, actionNote{Code: "undo_changed", Detail: "1"})
	})
	back, undone := c.startMoves(undo)
	if undone.Partitions != view.Partitions-1 {
		t.Errorf("undo of %d partitions, %d moved", undone.Partitions, view.Partitions)
	}
	if j := c.waitJob(back, 5*time.Minute); j.State != store.MoveDone {
		t.Fatalf("undo: %+v", j)
	}
	parts, _ = describe(t)
	for _, m := range view.Moves {
		p := partitionOf(t, parts, m.Topic, m.Partition)
		// A turn elects nobody, and the undo leaves that partition alone.
		if m.Partition == touched.Partition {
			if !slices.Equal(p.replicas, turned) {
				t.Errorf("%s/%d, turned by another tool: %v, want %v", m.Topic, m.Partition, p.replicas, turned)
			}
		} else if !slices.Equal(p.replicas, m.From) || int32(p.leader) != m.From[0] {
			t.Errorf("%s/%d undone: %v led by %d, want %v", m.Topic, m.Partition, p.replicas, p.leader, m.From)
		}
	}
	if left := throttles(t, topic); left != "" {
		t.Errorf("throttle left on %s after the undo", left)
	}
	if ends, read := count(t, topic); ends != sent || read != sent {
		t.Errorf("after the undo: %d acknowledged, %d in the log, %d read", sent, ends, read)
	}
}

// TestPlacementLeadersAndFactor is criteria 3 and 4.
func TestPlacementLeadersAndFactor(t *testing.T) {
	const topic = "factor-test"
	keepBench(t)
	mustTool(t, "kafka-topics.sh", "--create", "--topic", topic, "--replica-assignment", "1:5:9,2:6:10")
	t.Cleanup(func() { tool(t, "kafka-topics.sh", "--delete", "--topic", topic) })
	s := start(t, "auth:\n  mode: none\n", openBench())
	c := s.client()
	waitFor(t, "the topic", 30*time.Second, func() bool { return c.get("/api/v1/clusters/banc/topics/"+topic, nil) == 200 })

	// A leader that is not the first replica.
	if err := reassign(fmt.Sprintf(`{"version":1,"partitions":[{"topic":"%s","partition":0,"replicas":[5,1,9]}]}`, topic)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the order", 30*time.Second, func() bool {
		parts, _ := describe(t)
		return slices.Equal(partitionOf(t, parts, topic, 0).replicas, []int32{5, 1, 9})
	})
	a := action{"kind": "placement.leaders", "topic": topic}
	waitFor(t, "the plan of an election", 20*time.Second, func() bool { return c.plan(a).view(t).Partitions == 1 })
	c.apply(a)
	parts, _ := describe(t)
	if p := partitionOf(t, parts, topic, 0); p.leader != 5 {
		t.Errorf("led by %d", p.leader)
	}

	if p := c.plan(action{"kind": "placement.replication", "topic": topic, "replication": 1}); !p.blockedBy("replication_below_min_isr") {
		t.Errorf("under the minimum: %+v", p.Blockers)
	}
	id, _ := c.startMoves(action{"kind": "placement.replication", "topic": topic, "replication": 4})
	if j := c.waitJob(id, 2*time.Minute); j.State != store.MoveDone {
		t.Fatalf("to 4: %+v", j)
	}
	parts, _ = describe(t)
	for _, p := range parts {
		if p.topic == topic && (len(p.replicas) != 4 || !keepsTheRule(p.replicas)) {
			t.Errorf("to 4: %d: %v", p.partition, p.replicas)
		}
	}
	waitFor(t, "the capture of 4 replicas", 20*time.Second, func() bool {
		return !c.plan(action{"kind": "placement.replication", "topic": topic, "replication": 3}).blockedBy("no_change")
	})
	id, _ = c.startMoves(action{"kind": "placement.replication", "topic": topic, "replication": 3})
	if j := c.waitJob(id, 2*time.Minute); j.State != store.MoveDone {
		t.Fatalf("to 3: %+v", j)
	}
	parts, _ = describe(t)
	for _, p := range parts {
		if p.topic == topic && (len(p.replicas) != 3 || !keepsTheRule(p.replicas)) {
			t.Errorf("to 3: %d: %v", p.partition, p.replicas)
		}
	}
}

// TestPlacementControl is criterion 5: a job paused by hand, by a host lost, by
// a restart of Koncierge, then cancelled, its partitions back.
func TestPlacementControl(t *testing.T) {
	const topic = "control-test"
	keepBench(t)
	// Everything leaves broker 2: the lots wait for one another.
	var list []string
	for range 12 {
		list = append(list, "2:6:10")
	}
	mustTool(t, "kafka-topics.sh", "--create", "--topic", topic, "--replica-assignment", strings.Join(list, ","))
	t.Cleanup(func() { tool(t, "kafka-topics.sh", "--delete", "--topic", topic) })
	s := start(t, "auth:\n  mode: none\n", openBench())
	c := s.client()
	waitFor(t, "the topic", 30*time.Second, func() bool { return c.get("/api/v1/clusters/banc/topics/"+topic, nil) == 200 })
	// 16 MiB a partition: a follower fetches 1 MiB at a time whatever the throttle,
	// and a smaller partition would pass in one fetch.
	fill(t, topic, 1000, 200_000, 50_000)
	a := action{"kind": "placement.move", "topic": topic, "from": []int32{2}, "brokers": []int32{3, 4}, "rate": 256 << 10}
	waitFor(t, "the sizes of the replicas", 60*time.Second, func() bool { return c.plan(a).view(t).Bytes > 0 })

	id, view := c.startMoves(a)
	waitFor(t, "the first lot", 20*time.Second, func() bool { return c.job(id).Counts[store.ItemMoving] > 0 })
	if !moving(t) {
		t.Error("Kafka moves nothing")
	}
	if p := c.plan(action{"kind": "placement.rebalance"}); !p.blockedBy("move_job_running") {
		t.Errorf("a second job: %+v", p.Blockers)
	}

	// By hand: no new lot.
	c.jobCommand(id, "pause")
	sent := func(j store.MoveJob) int { return j.Counts[store.ItemMoving] + j.Counts[store.ItemDone] }
	first := sent(c.job(id))
	time.Sleep(12 * time.Second)
	if j := c.job(id); j.State != store.MovePaused || sent(j) != first {
		t.Errorf("during the pause: %+v, %d sent before", j, first)
	} else if j.Counts[store.ItemDone] != 0 {
		t.Errorf("16 MiB at 256 KiB/s went in seconds, the throttle holds nothing: %+v", j.Counts)
	}
	c.jobCommand(id, "resume")

	// A host lost: it stops by itself.
	docker(t, "stop", "-t", "2", "kafka-c-4")
	t.Cleanup(func() { exec.Command("docker", "start", "kafka-c-4").Run() })
	// The first capture without a broker waits for its requests to time out, and
	// the ISR may fall before it is gone from the listing.
	waitFor(t, "the pause of a lost broker", 2*time.Minute, func() bool {
		j := c.job(id)
		return j.State == store.MovePaused && (strings.HasPrefix(j.Reason, "broker_lost:12") || strings.HasPrefix(j.Reason, "under_min_isr:"))
	})
	var issues issuesOut
	if c.get("/api/v1/clusters/banc/issues", &issues) != 200 || issues.of("move_paused") == nil {
		t.Errorf("no problem shown: %+v", issues)
	}
	docker(t, "start", "kafka-c-4")
	var sum summary
	waitFor(t, "the broker back", 90*time.Second, func() bool {
		return c.get("/api/v1/clusters/banc/summary", &sum) == 200 && sum.Counts.Brokers == 12
	})
	c.jobCommand(id, "resume")

	// A restart: it waits for a click, and the moves go on in Kafka.
	s = s.restart()
	c = s.client()
	waitFor(t, "the pause of a restart", 30*time.Second, func() bool {
		j := c.job(id)
		return j.State == store.MovePaused && j.Reason == "restart"
	})
	first = sent(c.job(id))
	time.Sleep(12 * time.Second)
	if got := sent(c.job(id)); got != first {
		t.Errorf("a lot without a click: %d then %d", first, got)
	}
	c.jobCommand(id, "resume")

	// Cancelled with a lot on its way: what moved stays, the rest comes back,
	// no throttle left.
	waitFor(t, "a lot on its way", 5*time.Minute, func() bool { return c.job(id).Counts[store.ItemMoving] > 0 && moving(t) })
	c.jobCommand(id, "cancel")
	j := c.waitJob(id, time.Minute)
	if j.State != store.MoveCancelled {
		t.Fatalf("%+v", j)
	}
	waitFor(t, "the end of the moves", time.Minute, func() bool { return !moving(t) })
	if left := throttles(t, topic); left != "" {
		t.Errorf("throttle left on %s", left)
	}
	parts, _ := describe(t)
	var items struct {
		Items []store.MoveItem `json:"items"`
	}
	if status := c.get(fmt.Sprintf("%s/%d?limit=1000", movesURL, id), &items); status != 200 {
		t.Fatalf("items: %d", status)
	}
	if len(items.Items) != view.Partitions {
		t.Errorf("%d items, %d planned", len(items.Items), view.Partitions)
	}
	for _, it := range items.Items {
		p := partitionOf(t, parts, it.Topic, it.Partition)
		want := it.Before
		if it.State == store.ItemDone {
			want = it.After
		}
		if !slices.Equal(p.replicas, want) {
			t.Errorf("%s/%d %s: %v, want %v", it.Topic, it.Partition, it.State, p.replicas, want)
		}
	}
}

// TestPlacementDrain is criterion 6: a broker emptied, then stopped with no
// partition under-replicated; a broker lost, whose partitions find 3 copies.
func TestPlacementDrain(t *testing.T) {
	keepBench(t)
	s := start(t, "auth:\n  mode: none\n", openBench())
	c := s.client()
	var sum summary
	waitFor(t, "a healthy cluster", 90*time.Second, func() bool {
		return c.get("/api/v1/clusters/banc/summary", &sum) == 200 && sum.Counts.Brokers == 12 && sum.Counts.UnderReplicated == 0
	})

	broker := int32(12)
	p := c.plan(action{"kind": "placement.drain", "broker": broker})
	if p.Confirm != "12" {
		t.Errorf("confirm %q", p.Confirm)
	}
	id, _ := c.startMoves(action{"kind": "placement.drain", "broker": broker})
	if j := c.waitJob(id, 5*time.Minute); j.State != store.MoveDone || j.Counts[store.ItemFailed] != 0 {
		t.Fatalf("job: %+v", j)
	}
	parts, _ := describe(t)
	for _, x := range parts {
		if slices.Contains(x.replicas, broker) {
			t.Errorf("%s/%d stays on it: %v", x.topic, x.partition, x.replicas)
		}
	}
	docker(t, "stop", "-t", "2", "kafka-c-4")
	t.Cleanup(func() { exec.Command("docker", "start", "kafka-c-4").Run() })
	time.Sleep(5 * time.Second)
	if out := mustTool(t, "kafka-topics.sh", "--describe", "--under-replicated-partitions"); strings.TrimSpace(out) != "" {
		t.Errorf("stopped, it leaves partitions behind:\n%s", out)
	}
	docker(t, "start", "kafka-c-4")
	waitFor(t, "the broker back", 90*time.Second, func() bool {
		return c.get("/api/v1/clusters/banc/summary", &sum) == 200 && sum.Counts.Brokers == 12
	})

	// A broker lost, with its replicas.
	const lost = int32(11)
	docker(t, "stop", "-t", "2", "kafka-c-3")
	t.Cleanup(func() { exec.Command("docker", "start", "kafka-c-3").Run() })
	waitFor(t, "the broker lost", 60*time.Second, func() bool {
		return c.get("/api/v1/clusters/banc/summary", &sum) == 200 && sum.Counts.Brokers == 11
	})
	before, _ := describe(t)
	id, view := c.startMoves(action{"kind": "placement.drain", "broker": lost})
	if view.Partitions == 0 {
		t.Fatal("nothing to move off a lost broker")
	}
	if j := c.waitJob(id, 5*time.Minute); j.State != store.MoveDone || j.Counts[store.ItemFailed] != 0 {
		t.Fatalf("job: %+v", j)
	}
	parts, _ = describe(t)
	for _, x := range parts {
		was := partitionOf(t, before, x.topic, int32(x.partition))
		if slices.Contains(was.replicas, lost) && (slices.Contains(x.replicas, lost) || len(x.replicas) != len(was.replicas) || len(x.isr) != len(x.replicas)) {
			t.Errorf("%s/%d: %v, isr %v", x.topic, x.partition, x.replicas, x.isr)
		}
	}
}

// TestPlacementRebalance is the bench side of criterion 7: the plan seen is what
// the Kafka tools read at the end, and what broke the rule no longer does.
func TestPlacementRebalance(t *testing.T) {
	keepBench(t)
	s := start(t, "auth:\n  mode: none\n", openBench())
	c := s.client()
	var sum summary
	waitFor(t, "a healthy cluster", 90*time.Second, func() bool {
		return c.get("/api/v1/clusters/banc/summary", &sum) == 200 && sum.Counts.Brokers == 12 && sum.Counts.UnderReplicated == 0
	})
	// hot-events holds its 3 replicas on one host.
	broken := func(parts []oraclePartition) int {
		n := 0
		for _, x := range parts {
			if !keepsTheRule(x.replicas) {
				n++
			}
		}
		return n
	}
	before, _ := describe(t)
	if broken(before) == 0 {
		t.Fatal("the bench has lost its hot-events")
	}
	a := action{"kind": "placement.rebalance"}
	p := c.plan(a)
	if p.Confirm != "banc" {
		t.Errorf("confirm %q", p.Confirm)
	}
	id, view := c.startMoves(a)
	if j := c.waitJob(id, 5*time.Minute); j.State != store.MoveDone || j.Counts[store.ItemFailed] != 0 {
		t.Fatalf("job: %+v", j)
	}
	parts, _ := describe(t)
	if n := broken(parts); n != 0 {
		t.Errorf("%d partitions still break the rule", n)
	}
	for _, m := range view.Moves {
		if x := partitionOf(t, parts, m.Topic, m.Partition); !slices.Equal(x.replicas, m.To) {
			t.Errorf("%s/%d: %v, the preview said %v", m.Topic, m.Partition, x.replicas, m.To)
		}
	}
}
