//go:build bench

package recette

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

type actionNote struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

type offsetChange struct {
	Group     string `json:"group"`
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	Old       int64  `json:"old"`
	New       int64  `json:"new"`
}

type actionPlan struct {
	Kind        string         `json:"kind"`
	Destructive bool           `json:"destructive"`
	Confirm     string         `json:"confirm"`
	Blockers    []actionNote   `json:"blockers"`
	Warnings    []actionNote   `json:"warnings"`
	Changes     []offsetChange `json:"changes"`
	Fingerprint string         `json:"fingerprint"`
	// ExecutionToken is what the preview of a message.produce gives: its execution sends it back.
	ExecutionToken string          `json:"execution_token"`
	After          json.RawMessage `json:"after"`
}

func (p actionPlan) blockedBy(code string) bool {
	for _, n := range p.Blockers {
		if n.Code == code {
			return true
		}
	}
	return false
}

type action map[string]any

const actionsURL = "/api/v1/clusters/banc/actions/"

func (c *client) plan(a action) actionPlan {
	c.t.Helper()
	status, b := c.do("POST", actionsURL+"plan", a)
	if status != 200 {
		c.t.Fatalf("plan %v: %d %s", a["kind"], status, b)
	}
	var p actionPlan
	if err := json.Unmarshal(b, &p); err != nil {
		c.t.Fatal(err)
	}
	return p
}

func (c *client) execute(a action, p actionPlan, confirm string) (int, []byte) {
	c.t.Helper()
	body := action{"fingerprint": p.Fingerprint}
	if p.ExecutionToken != "" { // a message.produce runs once: the token of its preview
		body["execution_token"] = p.ExecutionToken
	}
	if confirm != "" {
		body["confirm"] = confirm
	}
	for k, v := range a {
		body[k] = v
	}
	return c.do("POST", actionsURL+"execute", body)
}

// apply previews an action, checks that nothing blocks it and runs it.
func (c *client) apply(a action) actionPlan {
	c.t.Helper()
	p := c.plan(a)
	if len(p.Blockers) != 0 {
		c.t.Fatalf("%v blocked: %+v", a["kind"], p.Blockers)
	}
	if status, b := c.execute(a, p, p.Confirm); status != 200 {
		c.t.Fatalf("execute %v: %d %s", a["kind"], status, b)
	}
	return p
}

// tool runs a Kafka tool, the oracle of criterion 4.
func tool(t *testing.T, name string, args ...string) (string, error) {
	t.Helper()
	cmd := append([]string{"exec", "-e", "JMX_PORT=", "-e", "KAFKA_JMX_PORT=", "kafka-a-1", "/opt/kafka/bin/" + name, "--bootstrap-server", "kafka-a:9092"}, args...)
	out, err := exec.Command("docker", cmd...).CombinedOutput()
	return string(out), err
}

func mustTool(t *testing.T, name string, args ...string) string {
	t.Helper()
	out, err := tool(t, name, args...)
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return out
}

func oracleTopic(t *testing.T, name string) string {
	t.Helper()
	out, err := tool(t, "kafka-topics.sh", "--describe", "--topic", name)
	if err != nil {
		return ""
	}
	return out
}

// oracleOffsets gives the committed offsets of a group on a topic.
func oracleOffsets(t *testing.T, group, topic string) map[int32]int64 {
	t.Helper()
	out, _ := tool(t, "kafka-consumer-groups.sh", "--describe", "--group", group)
	got := map[int32]int64{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[0] != group || f[1] != topic {
			continue
		}
		p, err := strconv.Atoi(f[2])
		if err != nil {
			t.Fatalf("line: %q", line)
		}
		if o, err := strconv.ParseInt(f[3], 10, 64); err == nil {
			got[int32(p)] = o
		}
	}
	return got
}

// TestConfigRefresh checks the button of the home page: what changed outside
// Koncierge shows at once, not at the next full reading.
func TestConfigRefresh(t *testing.T) {
	s := start(t, "auth:\n  mode: none\n", benchCluster("banc")+"    collect: {topology_interval: 2s, offsets_interval: 2s, config_interval: 1h}\n")
	c := s.client()
	waitFor(t, "the first reading", 30*time.Second, func() bool {
		return c.get("/api/v1/clusters/banc/topics/orders", nil) == 200
	})
	var seen struct {
		Config map[string]string `json:"config"`
	}
	t.Cleanup(func() {
		tool(t, "kafka-configs.sh", "--alter", "--entity-type", "topics", "--entity-name", "orders", "--delete-config", "retention.ms")
	})
	mustTool(t, "kafka-configs.sh", "--alter", "--entity-type", "topics", "--entity-name", "orders", "--add-config", "retention.ms=7200000")
	time.Sleep(5 * time.Second)
	c.get("/api/v1/clusters/banc/topics/orders", &seen)
	if seen.Config["retention.ms"] != "" {
		t.Errorf("read before its time: %+v", seen)
	}
	time.Sleep(10 * time.Second) // past the last reading, which a refresh would not repeat
	if status, b := c.do("POST", "/api/v1/clusters/banc/refresh", action{}); status != 200 {
		t.Fatalf("refresh: %d %s", status, b)
	}
	c.get("/api/v1/clusters/banc/topics/orders", &seen)
	if seen.Config["retention.ms"] != "7200000" {
		t.Errorf("after a refresh: %+v", seen)
	}
}

// TestActionsShown checks what an operator sees right after a change, at the
// default pace of the captures: the view does not wait for the next one.
func TestActionsShown(t *testing.T) {
	s := start(t, "auth:\n  mode: none\n", benchCluster("banc")+"    actions: {enabled: true}\n")
	c := s.client()
	waitFor(t, "the first reading", 30*time.Second, func() bool {
		return c.get("/api/v1/clusters/banc/topics/orders", nil) == 200
	})
	t.Cleanup(func() { tool(t, "kafka-topics.sh", "--delete", "--topic", "recette-shown-.*") })
	for round := range 8 {
		topic := fmt.Sprintf("recette-shown-%d-%d", time.Now().UnixMilli(), round)
		c.apply(action{"kind": "topic.create", "topic": topic, "partitions": 3, "replication": 3})
		if status := c.get("/api/v1/clusters/banc/topics/"+topic, nil); status != 200 {
			t.Errorf("round %d: the view misses the new topic: %d", round, status)
		}
		// A preview reads a broker of its own, which may not know the topic yet.
		del := action{"kind": "topic.delete", "topic": topic}
		waitFor(t, "the preview of the deletion", 5*time.Second, func() bool {
			status, _ := c.do("POST", actionsURL+"plan", del)
			return status == 200
		})
		c.apply(del)
		if status := c.get("/api/v1/clusters/banc/topics/"+topic, nil); status != 404 {
			t.Errorf("round %d: the view keeps the deleted topic: %d", round, status)
		}
	}
}

// TestC4Actions is criterion 4 on the bench, each action against the Kafka
// tools, with the message of criterion 5 that is written then read again.
func TestC4Actions(t *testing.T) {
	// Writing messages is a door of its own, closed by default: produce.
	s := start(t, ldapAuth(), fastCluster("banc")+"    actions: {enabled: true, produce: true}\n")
	alice, bob := s.client(), s.client()
	if status, _ := alice.login("alice", "alice-banc"); status != 200 {
		t.Fatalf("alice: %d", status)
	}
	if status, _ := bob.login("bob", "bob-banc"); status != 200 {
		t.Fatalf("bob: %d", status)
	}
	waitFor(t, "the first reading", 30*time.Second, func() bool {
		return alice.get("/api/v1/clusters/banc/topics/orders", nil) == 200
	})
	topic := fmt.Sprintf("recette-c4-%d", time.Now().UnixMilli())
	first, second := topic+"-a", topic+"-b"
	t.Cleanup(func() {
		tool(t, "kafka-topics.sh", "--delete", "--topic", topic)
		tool(t, "kafka-consumer-groups.sh", "--delete", "--group", first)
		tool(t, "kafka-consumer-groups.sh", "--delete", "--group", second)
	})

	// Create: nothing is written before the confirmation.
	create := action{"kind": "topic.create", "topic": topic, "partitions": 3, "replication": 3, "config": map[string]string{"min.insync.replicas": "2"}}
	p := alice.plan(create)
	if len(p.Blockers) != 0 || p.Destructive {
		t.Fatalf("create: %+v", p)
	}
	if status, _ := alice.execute(create, actionPlan{}, ""); status != 409 {
		t.Errorf("execute without a preview: %d", status)
	}
	if got := oracleTopic(t, topic); got != "" {
		t.Fatalf("written without a confirmation: %s", got)
	}
	if status, b := alice.execute(create, p, ""); status != 200 {
		t.Fatalf("create: %d %s", status, b)
	}
	if got := oracleTopic(t, topic); !strings.Contains(got, "PartitionCount: 3") || !strings.Contains(got, "ReplicationFactor: 3") {
		t.Errorf("oracle after create: %s", got)
	}
	if status := alice.get("/api/v1/clusters/banc/topics/"+topic, nil); status != 200 {
		t.Errorf("the view misses the new topic: %d", status)
	}

	// Add partitions.
	alice.apply(action{"kind": "topic.partitions", "topic": topic, "partitions": 6})
	if got := oracleTopic(t, topic); !strings.Contains(got, "PartitionCount: 6") {
		t.Errorf("oracle after partitions: %s", got)
	}

	// Change a configuration, and back.
	alice.apply(action{"kind": "topic.config", "topic": topic, "config": map[string]any{"retention.ms": "3600000"}})
	configs := func() string {
		return mustTool(t, "kafka-configs.sh", "--describe", "--entity-type", "topics", "--entity-name", topic)
	}
	if got := configs(); !strings.Contains(got, "retention.ms=3600000") {
		t.Errorf("oracle after config: %s", got)
	}
	var seen struct {
		Config map[string]string `json:"config"`
	}
	alice.get("/api/v1/clusters/banc/topics/"+topic, &seen)
	if seen.Config["retention.ms"] != "3600000" {
		t.Errorf("the view keeps the old value: %+v", seen)
	}

	// A message written then read again, by Koncierge and by Kafka.
	produce := action{"kind": "message.produce", "topic": topic, "partition": 1, "key": "k-1", "value": `{"from":"recette"}`}
	status, b := alice.execute(produce, alice.plan(produce), "")
	if status != 200 {
		t.Fatalf("produce: %d %s", status, b)
	}
	var written struct {
		Result struct {
			Partition int32 `json:"partition"`
			Offset    int64 `json:"offset"`
		} `json:"result"`
	}
	if err := json.Unmarshal(b, &written); err != nil {
		t.Fatal(err)
	}
	var read page
	base := fmt.Sprintf("/api/v1/clusters/banc/topics/%s/messages?partition=1&offset=%d&limit=1", topic, written.Result.Offset)
	if status := alice.get(base, &read); status != 200 || len(read.Items) != 1 || read.Items[0].Key.Text != "k-1" || !sameJSON(read.Items[0].Value.Text, `{"from":"recette"}`) {
		t.Errorf("read back: %d %+v", status, read)
	}
	if rows := consume(t, topic, 1, int(written.Result.Offset), 1); rows[0][0] != "k-1" || !sameJSON(rows[0][1], `{"from":"recette"}`) {
		t.Errorf("oracle of the message: %q", rows)
	}

	// A gesture of messages with keys (the topic has 6 partitions by now): the partition that the preview announces for each is the
	// one where the consumer of Kafka reads it, at the offset of the answer, and each carries the header of Koncierge.
	batchKeys := []string{"b26-10492", "b26-20311", "b26-10492", "b26-77001", "b26-31337", "b26-58213"}
	var batchMessages []map[string]any
	for i, k := range batchKeys {
		batchMessages = append(batchMessages, map[string]any{"key": k, "value": fmt.Sprintf(`{"n":%d}`, i), "headers": map[string]string{"trace-id": fmt.Sprint("t", i)}})
	}
	gesture := action{"kind": "message.produce", "topic": topic, "messages": batchMessages}
	gp := alice.plan(gesture)
	var announced struct {
		Count      int `json:"count"`
		Partitions int `json:"partitions"`
		Messages   []struct {
			Partition   int    `json:"partition"`
			PartitionBy string `json:"partition_by"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(gp.After, &announced); err != nil || len(gp.Blockers) != 0 || announced.Count != len(batchKeys) || announced.Partitions != 6 || len(announced.Messages) != len(batchKeys) {
		t.Fatalf("the preview of the gesture: %v %+v %s", err, gp.Blockers, gp.After)
	}
	status, b = alice.execute(gesture, gp, "")
	var gestureDone struct {
		Result struct {
			Status   string `json:"status"`
			Written  int    `json:"written"`
			Messages []struct {
				State     string `json:"state"`
				Partition int    `json:"partition"`
				Offset    int    `json:"offset"`
			} `json:"messages"`
		} `json:"result"`
		Warning *actionNote `json:"warning"`
	}
	if status != 200 || json.Unmarshal(b, &gestureDone) != nil || gestureDone.Warning != nil || gestureDone.Result.Status != "written" || gestureDone.Result.Written != len(batchKeys) {
		t.Fatalf("the gesture: %d %s", status, b)
	}
	type landed struct{ partition, offset int }
	var batchAt []landed
	for i, m := range gestureDone.Result.Messages {
		if announced.Messages[i].PartitionBy != "key" || m.State != "written" || m.Partition != announced.Messages[i].Partition {
			t.Errorf("message %d: the preview said the partition %d by %s, the answer %+v", i, announced.Messages[i].Partition, announced.Messages[i].PartitionBy, m)
			continue
		}
		batchAt = append(batchAt, landed{m.Partition, m.Offset})
		if rows := consume(t, topic, m.Partition, m.Offset, 1); rows[0][0] != batchKeys[i] || !sameJSON(rows[0][1], fmt.Sprintf(`{"n":%d}`, i)) {
			t.Errorf("oracle of the message %d of the gesture, at %d/%d: %q", i, m.Partition, m.Offset, rows)
		}
	}
	if announced.Messages[0].Partition != announced.Messages[2].Partition {
		t.Errorf("the same key goes to the partitions %d and %d", announced.Messages[0].Partition, announced.Messages[2].Partition)
	}

	// Align analytics on billing, then restore.
	before := oracleOffsets(t, "analytics", "orders")
	if len(before) == 0 {
		t.Fatal("no offsets of analytics in the oracle")
	}
	billing := oracleOffsets(t, "billing", "orders")
	align := action{"kind": "offsets.align", "group": "analytics", "source": "billing", "topics": []string{"orders"}}
	p = alice.plan(align)
	if len(p.Blockers) != 0 || len(p.Changes) == 0 {
		t.Fatalf("align: %+v", p)
	}
	for _, c := range p.Changes {
		// The tool prints a dash where the group never committed.
		want, committed := before[c.Partition]
		if !committed {
			want = -1
		}
		if c.Group != "analytics" || c.Topic != "orders" || c.Old != want || c.New != billing[c.Partition] {
			t.Errorf("preview %+v, oracle %d, billing %d", c, want, billing[c.Partition])
		}
	}
	if got := oracleOffsets(t, "analytics", "orders"); fmt.Sprint(got) != fmt.Sprint(before) {
		t.Fatalf("moved by the preview: %v, was %v", got, before)
	}
	if status, b := alice.execute(align, p, ""); status != 200 {
		t.Fatalf("align: %d %s", status, b)
	}
	moved := oracleOffsets(t, "analytics", "orders")
	if fmt.Sprint(moved) != fmt.Sprint(billing) {
		t.Errorf("aligned: %v, billing %v", moved, billing)
	}
	var journal []struct {
		ID      int64           `json:"id"`
		Actor   string          `json:"actor"`
		Action  string          `json:"action"`
		Target  string          `json:"target"`
		Details json.RawMessage `json:"details"`
	}
	if status := alice.get("/api/v1/audit?cluster=banc", &journal); status != 200 {
		t.Fatalf("journal: %d", status)
	}
	var aligned int64
	for _, e := range journal {
		if e.Action == "action.offsets.align" && e.Actor == "alice" && e.Target == "banc/analytics" {
			aligned = e.ID
			break
		}
	}
	if aligned == 0 {
		t.Fatalf("the alignment is not on the record: %+v", journal)
	}
	alice.apply(action{"kind": "offsets.restore", "audit_id": aligned})
	if got := oracleOffsets(t, "analytics", "orders"); fmt.Sprint(got) != fmt.Sprint(before) {
		t.Errorf("after restore: %v, was %v", got, before)
	}

	// An active group is refused, by the plan and by Kafka's rule behind it.
	active := action{"kind": "offsets.reset", "group": "billing", "to": "earliest", "force": true}
	p = alice.plan(active)
	if !p.blockedBy("group_active") {
		t.Fatalf("active group: %+v", p)
	}
	if status, b := alice.execute(active, p, ""); status != 409 {
		t.Errorf("active group: %d %s", status, b)
	}

	// Offsets of groups without members, deleted and cleaned on the real thing.
	alice.apply(action{"kind": "offsets.reset", "group": first, "to": "latest", "topics": []string{topic}})
	alice.apply(action{"kind": "offsets.reset", "group": second, "to": "earliest", "topics": []string{topic}, "force": true})
	if got := oracleOffsets(t, first, topic); len(got) != 6 || got[1] != written.Result.Offset+1 {
		t.Fatalf("group created by a reset: %v", got)
	}
	del := action{"kind": "offsets.delete", "group": second, "topics": []string{topic}, "only": []int32{5}}
	p = alice.plan(del)
	if !p.Destructive || p.Confirm != second || len(p.Changes) != 1 {
		t.Fatalf("delete offsets: %+v", p)
	}
	if status, b := alice.execute(del, p, second); status != 200 {
		t.Fatalf("delete offsets: %d %s", status, b)
	}
	if got := oracleOffsets(t, second, topic); len(got) != 5 {
		t.Errorf("after deleting one offset: %v", got)
	}
	clean := action{"kind": "offsets.clean", "topics": []string{topic}}
	p = alice.apply(clean)
	if len(p.Changes) != 5 || p.Changes[0].Group != second {
		t.Errorf("clean: %+v", p.Changes)
	}
	if got := oracleOffsets(t, second, topic); len(got) != 0 {
		t.Errorf("after clean: %v", got)
	}

	// A reader changes nothing, whatever the action.
	for _, a := range []action{create, align, active, produce, {"kind": "topic.delete", "topic": topic}} {
		for _, path := range []string{"plan", "execute"} {
			if status, _ := bob.do("POST", actionsURL+path, a); status != 403 {
				t.Errorf("reader on %s %v: %d", path, a["kind"], status)
			}
		}
	}

	// Delete: the name, typed again.
	drop := action{"kind": "topic.delete", "topic": topic}
	p = alice.plan(drop)
	if !p.Destructive || p.Confirm != topic {
		t.Fatalf("delete: %+v", p)
	}
	if status, _ := alice.execute(drop, p, "not-the-name"); status != 400 {
		t.Errorf("wrong name: %d", status)
	}
	if oracleTopic(t, topic) == "" {
		t.Fatal("deleted with the wrong name")
	}
	if status, b := alice.execute(drop, p, topic); status != 200 {
		t.Fatalf("delete: %d %s", status, b)
	}
	waitFor(t, "the deletion", 30*time.Second, func() bool {
		return !strings.Contains(mustTool(t, "kafka-topics.sh", "--list"), topic)
	})
	if status := alice.get("/api/v1/clusters/banc/topics/"+topic, nil); status != 404 {
		t.Errorf("the view keeps the deleted topic: %d", status)
	}

	// The journal: who, what, and what it was before.
	if status := alice.get("/api/v1/audit?cluster=banc&limit=50", &journal); status != 200 {
		t.Fatalf("journal: %d", status)
	}
	byAction := map[string]int{}
	for _, e := range journal {
		if e.Actor == "alice" && strings.HasPrefix(e.Action, "action.") {
			byAction[e.Action]++
		}
		if e.Action == "action.message.produce" && strings.Contains(string(e.Details), "recette") {
			t.Errorf("the journal holds the contents: %s", e.Details)
		}
		if e.Action == "action.offsets.align" && !strings.Contains(string(e.Details), `"old":`) {
			t.Errorf("no value before: %s", e.Details)
		}
	}
	// The header of Koncierge on each message of the gesture is the number of the entry of the journal that says it (one entry: the
	// gesture), the header typed is there, and the consumer of Kafka reads both.
	var gestureEntry int64
	for _, e := range journal {
		if e.Action == "action.message.produce" && strings.Contains(string(e.Details), `"count":6`) {
			gestureEntry = e.ID
		}
	}
	if gestureEntry == 0 {
		t.Errorf("no entry of the gesture in the journal")
	}
	for i, at := range batchAt {
		line := consumeWithHeaders(t, topic, at.partition, at.offset)
		if want := fmt.Sprintf("trace-id:t%d,koncierge-produced:act-%d|%s|", i, gestureEntry, batchKeys[i]); !strings.HasPrefix(line, want) {
			t.Errorf("message %d of the gesture at %d/%d reads %q, wanted it to begin with %q", i, at.partition, at.offset, line, want)
		}
	}
	for _, kind := range []string{"topic.create", "topic.partitions", "topic.config", "message.produce", "offsets.align", "offsets.restore", "offsets.reset", "offsets.delete", "offsets.clean", "topic.delete"} {
		if byAction["action."+kind] == 0 {
			t.Errorf("%s is not on the record: %v", kind, byAction)
		}
	}
}

// consumeWithHeaders reads one message with the console consumer of Kafka and gives its line: the headers, the key and the value
// separated by |, as print.headers prints them.
func consumeWithHeaders(t *testing.T, topic string, partition, offset int) string {
	t.Helper()
	out, err := exec.Command("docker", "exec", "-e", "JMX_PORT=", "-e", "KAFKA_JMX_PORT=", "kafka-a-1",
		"/opt/kafka/bin/kafka-console-consumer.sh", "--bootstrap-server", "kafka-a:9092", "--topic", topic,
		"--partition", fmt.Sprint(partition), "--offset", fmt.Sprint(offset), "--max-messages", "1",
		"--property", "print.headers=true", "--property", "print.key=true", "--property", "key.separator=|", "--timeout-ms", "15000").Output()
	if err != nil {
		t.Fatalf("kafka-console-consumer: %v\n%s", err, out)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if !strings.HasPrefix(line, "Option --property is deprecated") { // Kafka 4.x says so; 3.9 knows only this option
			return line
		}
	}
	t.Fatalf("kafka-console-consumer printed no message: %q", out)
	return ""
}

// TestActionsClosed: a cluster that does not open its actions writes nothing.
func TestActionsClosed(t *testing.T) {
	s := start(t, ldapAuth(), fastCluster("banc"))
	alice := s.client()
	if status, _ := alice.login("alice", "alice-banc"); status != 200 {
		t.Fatalf("alice: %d", status)
	}
	waitFor(t, "the first reading", 30*time.Second, func() bool {
		return alice.get("/api/v1/clusters/banc/topics/orders", nil) == 200
	})
	if status, b := alice.do("POST", actionsURL+"plan", action{"kind": "topic.delete", "topic": "orders"}); status != 403 || !strings.Contains(string(b), "actions_disabled") {
		t.Errorf("closed cluster: %d %s", status, b)
	}
}
