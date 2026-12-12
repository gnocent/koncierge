//go:build bench

package recette

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

// Criterion 6 of the v10 on a real Kafka: partitions of two topics are reassigned in one job, and a
// partial undo puts back the partitions picked and no other. The bench is banc-consoles/offsets (four
// brokers in KRaft, 1 to 4), the image is KC_KAFKA_IMAGE (recette/pass-parts.sh plays 3.9.2 and 4.4.0).
// The oracle is Kafka itself, asked by franz-go (kadm Metadata, the reassignments under way) and
// the tools of Kafka, never the API of Koncierge. The facts that the run finds out are logged as
// "fact: ..." lines.

// partsKey names a partition the way the checks do.
func partsKey(topic string, id int32) string { return fmt.Sprintf("%s/%d", topic, id) }

// partsLayouts are the replicas of each partition at the start (replica-assignment of
// kafka-topics.sh: the partitions are separated by commas, the replicas by colons). Broker 1 holds
// partitions 0, 2 and 3 of the first topic and 0, 2 and 3 of the second, so that some partitions
// that it holds are not picked.
var partsLayouts = map[string]string{
	"parts-a": "1:2:3,2:3:4,1:3:4,1:2:4,2:3:4,3:4:2",
	"parts-b": "1:2,2:3,1:4,1:3",
}

// partsPicked are the partitions the move takes, by topic.
var partsPicked = map[string][]int32{"parts-a": {0, 2}, "parts-b": {0, 2}}

// placements asks Kafka for the replicas of the topics.
func (b *offsBench) placements(topics ...string) map[string][]int32 {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	md, err := b.adm.Metadata(ctx, topics...)
	if err != nil {
		b.t.Fatalf("metadata: %v", err)
	}
	out := map[string][]int32{}
	for name, td := range md.Topics {
		if td.Err != nil {
			b.t.Fatalf("topic %s: %v", name, td.Err)
		}
		for id, p := range td.Partitions {
			out[partsKey(name, id)] = slices.Clone(p.Replicas)
		}
	}
	return out
}

// settled says whether Kafka has finished every reassignment of the topics and has every replica in the
// ISR: the replicas that Metadata gives then are the final ones.
func (b *offsBench) settled(topics ...string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	md, err := b.adm.Metadata(ctx, topics...)
	if err != nil {
		return false
	}
	set := kadm.TopicsSet{}
	for name, td := range md.Topics {
		for id, p := range td.Partitions {
			if p.Err != nil || len(p.ISR) != len(p.Replicas) || p.Leader < 0 {
				return false
			}
			set.Add(name, id)
		}
	}
	under, err := b.adm.ListPartitionReassignments(ctx, set)
	if err != nil {
		return false
	}
	for _, parts := range under {
		if len(parts) > 0 {
			return false
		}
	}
	return len(md.Topics) == len(topics)
}

func (b *offsBench) waitSettled(what string, topics ...string) {
	b.t.Helper()
	waitFor(b.t, what, 3*time.Minute, func() bool { return b.settled(topics...) })
}

// TestRealPartsAndPartialUndo moves partitions of two topics in a single job, then takes back some
// of them, one of which was moved by hand in between.
func TestRealPartsAndPartialUndo(t *testing.T) {
	b := offsUp(t)
	// The workstation is limited by its CPU: the brokers are capped, as the other passes do.
	for _, n := range []string{"1", "2", "3", "4"} {
		if out, err := exec.Command("docker", "update", "--cpus", env("KC_BROKER_CPU_CAP", "0.5"), "kc-offsets-n"+n).CombinedOutput(); err != nil {
			t.Fatalf("docker update: %v\n%s", err, out)
		}
	}
	topics := []string{"parts-a", "parts-b"}
	for _, name := range topics {
		b.tool("kafka-topics.sh", "--create", "--topic", name, "--replica-assignment", partsLayouts[name])
	}
	b.waitSettled("the topics created", topics...)
	ctx := context.Background()
	sent := 0
	for _, name := range topics {
		for p := range strings.Split(partsLayouts[name], ",") {
			for i := range 20 {
				if res := b.prod.ProduceSync(ctx, &kgo.Record{Topic: name, Partition: int32(p), Value: fmt.Appendf(nil, "record %d", i)}); res.FirstErr() != nil {
					t.Fatalf("produce: %v", res.FirstErr())
				}
				sent++
			}
		}
	}
	t.Logf("fact: %d records produced to %v", sent, topics)

	initial := b.placements(topics...)
	for topic, layout := range partsLayouts {
		for i, replicas := range strings.Split(layout, ",") {
			var want []int32
			for _, r := range strings.Split(replicas, ":") {
				n, _ := strconv.Atoi(r)
				want = append(want, int32(n))
			}
			if got := initial[partsKey(topic, int32(i))]; !slices.Equal(got, want) {
				t.Fatalf("Kafka made %s with %v, wanted %v", partsKey(topic, int32(i)), got, want)
			}
		}
	}

	s := start(t, "auth:\n  mode: none\n", offsCluster("banc", offsPlain, offsFastNoStream, "    actions: {enabled: true}\n"))
	c := s.client()
	var sum struct {
		Counts struct {
			Partitions      int `json:"partitions"`
			UnderReplicated int `json:"under_replicated"`
		} `json:"counts"`
	}
	waitFor(t, "the first reading", 60*time.Second, func() bool {
		return c.get("/api/v1/clusters/banc/summary", &sum) == 200 && sum.Counts.Partitions >= 10 && sum.Counts.UnderReplicated == 0
	})

	// One move, partitions of both topics.
	var parts []map[string]any
	for _, name := range topics {
		parts = append(parts, map[string]any{"topic": name, "partitions": partsPicked[name]})
	}
	move := action{"kind": "placement.move", "from": []int32{1}, "brokers": []int32{2, 3, 4}, "parts": parts}
	job, view := c.startMoves(move)
	if view.Partitions != 4 || len(view.Moves) != 4 {
		t.Errorf("the plan counts %d partitions and %d moves, want 4 and 4", view.Partitions, len(view.Moves))
	}
	if j := c.waitJob(job, 3*time.Minute); j.State != "done" || j.Counts["done"] != 4 || len(j.Counts) != 1 {
		t.Fatalf("job %d: %+v", job, j)
	}
	b.waitSettled("the replicas settled after the move", topics...)
	after := b.placements(topics...)
	t.Logf("fact: job %d done; replicas before -> after, by Kafka: %s", job, diffPlacements(initial, after))
	picked := map[string]bool{}
	for topic, ids := range partsPicked {
		for _, id := range ids {
			picked[partsKey(topic, id)] = true
		}
	}
	for k, was := range initial {
		now := after[k]
		if !picked[k] {
			if !slices.Equal(now, was) {
				t.Errorf("%s was not picked and changed: %v -> %v", k, was, now)
			}
			continue
		}
		if slices.Contains(now, 1) || len(now) != len(was) {
			t.Errorf("%s: %v -> %v, broker 1 should be gone and the factor kept", k, was, now)
		}
		for _, r := range was {
			if r != 1 && !slices.Contains(now, r) {
				t.Errorf("%s: %v -> %v, the replica on broker %d was not asked to move", k, was, now, r)
			}
		}
	}
	// A single job.
	var list struct {
		Items []struct {
			ID int64 `json:"id"`
		} `json:"items"`
	}
	if c.get(movesURL, &list) != 200 || len(list.Items) != 1 || list.Items[0].ID != job {
		t.Errorf("jobs after the move: %+v, want only %d", list.Items, job)
	}

	// A partition of the job moved by hand: Kafka reassigns it, Koncierge has to say so.
	const handTopic, handPart = "parts-a", int32(0)
	hand := []int32{3, 4, 1}
	plan := fmt.Sprintf(`{"version":1,"partitions":[{"topic":"%s","partition":%d,"replicas":[3,4,1]}]}`, handTopic, handPart)
	if out, err := exec.Command("docker", "exec", "kc-offsets-n1", "sh", "-c",
		"echo '"+plan+"' > /tmp/hand.json && /opt/kafka/bin/kafka-reassign-partitions.sh --bootstrap-server kc-offsets-n1:9092 --reassignment-json-file /tmp/hand.json --execute").CombinedOutput(); err != nil {
		t.Fatalf("reassignment by hand: %v\n%s", err, out)
	}
	// The tool returns once Kafka has accepted the request: the replicas are those asked, and settled,
	// only a moment later.
	waitFor(t, "the partition moved by hand", 3*time.Minute, func() bool {
		return slices.Equal(b.placements(handTopic)[partsKey(handTopic, handPart)], hand) && b.settled(topics...)
	})
	between := b.placements(topics...)
	waitFor(t, "Koncierge to read the move by hand", 30*time.Second, func() bool {
		var u struct {
			Topics []struct {
				Topic string  `json:"topic"`
				Moved []int32 `json:"moved"`
			} `json:"topics"`
		}
		if c.get(fmt.Sprintf("%s/%d/undoable", movesURL, job), &u) != 200 {
			return false
		}
		for _, x := range u.Topics {
			if x.Topic == handTopic && slices.Contains(x.Moved, handPart) {
				return true
			}
		}
		return false
	})

	// A partial undo: one partition of each topic, the one of parts-a being the one moved by hand.
	undo := action{"kind": "placement.undo", "job": job, "parts": []map[string]any{
		{"topic": "parts-a", "partitions": []int32{0}}, {"topic": "parts-b", "partitions": []int32{0}}}}
	p := c.plan(undo)
	if len(p.Blockers) != 0 {
		t.Fatalf("undo blocked: %+v", p.Blockers)
	}
	var uv struct {
		Partitions int `json:"partitions"`
		Since      []struct {
			Topic     string  `json:"topic"`
			Partition int32   `json:"partition"`
			Left      []int32 `json:"left"`
		} `json:"since"`
	}
	if err := json.Unmarshal(p.After, &uv); err != nil {
		t.Fatal(err)
	}
	moved := false
	for _, w := range p.Warnings {
		moved = moved || w.Code == "undo_moved_since"
	}
	if uv.Partitions != 2 || !moved || len(uv.Since) != 1 || uv.Since[0].Topic != handTopic || uv.Since[0].Partition != handPart || !slices.Equal(uv.Since[0].Left, after[partsKey(handTopic, handPart)]) {
		t.Errorf("preview of the undo: %d partitions, warnings %+v, since %+v; the job had left %v", uv.Partitions, p.Warnings, uv.Since, after[partsKey(handTopic, handPart)])
	}
	status, body := c.execute(undo, p, p.Confirm)
	if status != 200 {
		t.Fatalf("execute the undo: %d %s", status, body)
	}
	var res struct {
		Result struct {
			Job int64 `json:"job"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &res); err != nil || res.Result.Job == 0 || res.Result.Job == job {
		t.Fatalf("no job for the undo: %v %s", err, body)
	}
	if j := c.waitJob(res.Result.Job, 3*time.Minute); j.State != "done" || j.Counts["done"] != 2 || len(j.Counts) != 1 {
		t.Fatalf("job of the undo %d: %+v", res.Result.Job, j)
	}
	b.waitSettled("the replicas settled after the undo", topics...)
	final := b.placements(topics...)
	t.Logf("fact: undo job %d done; replicas between (after the move by hand) -> final, by Kafka: %s", res.Result.Job, diffPlacements(between, final))
	back := map[string]bool{partsKey("parts-a", 0): true, partsKey("parts-b", 0): true}
	for k := range initial {
		want := between[k]
		if back[k] {
			want = initial[k]
		}
		if !slices.Equal(final[k], want) {
			t.Errorf("%s: %v at the end, want %v (%s)", k, final[k], want, map[bool]string{true: "back to its place before the job", false: "left where it was"}[back[k]])
		}
	}
	// The partitions not picked keep the place the job gave them.
	for _, k := range []string{partsKey("parts-a", 2), partsKey("parts-b", 2)} {
		if !slices.Equal(final[k], after[k]) || slices.Equal(final[k], initial[k]) {
			t.Errorf("%s: %v, the job left it %v, it was %v", k, final[k], after[k], initial[k])
		}
	}
	// Two jobs now.
	if c.get(movesURL, &list) != 200 || len(list.Items) != 2 {
		t.Errorf("jobs at the end: %+v, want 2", list.Items)
	}
}

// diffPlacements lists, sorted, the partitions whose replicas differ.
func diffPlacements(from, to map[string][]int32) string {
	var out []string
	for k, a := range from {
		if b := to[k]; !slices.Equal(a, b) {
			out = append(out, fmt.Sprintf("%s %v->%v", k, a, b))
		}
	}
	slices.Sort(out)
	if len(out) == 0 {
		return "none"
	}
	return strings.Join(out, ", ")
}
