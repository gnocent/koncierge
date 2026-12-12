//go:build bench

package recette

import (
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// Item T7.2 of the v21 on a real Kafka, on the bench banc-consoles/offsets (recette/pass-parts.sh throttle plays
// 3.9.2 and 4.4.0). A topic of 2,000 partitions with a replication factor of 3 (four brokers of 256 MB hold 1,500
// replicas each), every partition on the broker 1, has the replica of the broker 1 of the last 1,600 or so of its
// partitions moved to the broker that holds none of them, by a job started through the API of Koncierge. The test
// computes what naming every replica in place of the partitions that move in one value would take: more than the
// 30,000 bytes that the code holds a value to (valueBytes in internal/moves) and than the 32,767 that Kafka takes. The
// job names only the lot that is moving in leader.replication.throttled.replicas and
// follower.replication.throttled.replicas. The oracles are Kafka's: the configuration of the topic read in a tight
// loop through the API of administration (DescribeConfigs, franz-go) and, every 10 s, by kafka-configs.sh --describe
// in the container:
//
//   - every value read of the two configurations is at most 30,000 bytes, and the job is made of several lots (the
//     values that were read differ, many times);
//   - the job ends done, with every partition moved (Metadata of Kafka);
//   - at the end kafka-configs.sh says that the topic names no throttled replica and that no broker holds a rate:
//     the throttle is lifted.
//
// A lot is at most 5 moves out of a broker at once (internal/moves PerBroker), a step lasts 5 s and every move of the
// bench leaves the broker 1: the job takes about 5 s for 5 partitions. The facts that the run finds out are logged as
// "fact: ..." lines.

const (
	thrTopic = "thr-big-t"
	thrParts = 2000
	// thrMax is what the code holds a value to (valueBytes), thrKafka what Kafka takes.
	thrMax   = 30_000
	thrKafka = 32_767
)

// thrLayout is the replicas of a partition at the start: the broker 1 and two of the three others, the one that is left
// out going round (2, 3, 4).
func thrLayout(p int) []int32 {
	out := 2 + int32(p%3)
	r := []int32{1}
	for id := int32(2); id <= 4; id++ {
		if id != out {
			r = append(r, id)
		}
	}
	return r
}

// thrLeft is the broker that holds no replica of a partition: where the job sends the replica of the broker 1.
func thrLeft(p int) int32 { return 2 + int32(p%3) }

// thrNamed is the length of what a throttle names of a partition on the leader side, for the replicas given.
func thrNamed(p int, replicas []int32) int {
	n := 0
	for _, id := range replicas {
		n += len(fmt.Sprintf("%d:%d,", p, id))
	}
	return n
}

// thrFirst is the first partition that the job takes: it takes this one and all that follow, the replicas in place of
// which would hold more than 30,000 bytes in one value of the leader side (a margin of 500 bytes).
func thrFirst() (from, bytes int) {
	for p := thrParts - 1; p >= 0; p-- {
		bytes += thrNamed(p, thrLayout(p))
		if bytes > thrMax+500 {
			return p, bytes
		}
	}
	return 0, bytes
}

// thrSample is what kafka-configs --describe said of the topic at a time.
type thrSample struct {
	at               time.Time
	leader, follower string
}

// thrConfigs is the value of the two configurations of the throttle of a topic, as kafka-configs.sh --describe says it.
func thrConfigs(topic string) (leader, follower string, err error) {
	out, err := exec.Command("docker", "exec", "kc-offsets-n1", "/opt/kafka/bin/kafka-configs.sh", "--bootstrap-server", "kc-offsets-n1:9092",
		"--describe", "--entity-type", "topics", "--entity-name", topic).CombinedOutput()
	if err != nil {
		return "", "", fmt.Errorf("%v: %s", err, out)
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		// "leader.replication.throttled.replicas=0:1,1:2 sensitive=false synonyms={...}": the value comes first.
		for key, dst := range map[string]*string{"leader.replication.throttled.replicas=": &leader, "follower.replication.throttled.replicas=": &follower} {
			if rest, ok := strings.CutPrefix(line, key); ok {
				*dst, _, _ = strings.Cut(rest, " ")
			}
		}
	}
	return leader, follower, nil
}

// thrSeen is what the tight loop of DescribeConfigs saw of the two configurations.
type thrSeen struct {
	readings      int
	lead, foll    map[string]int // the values seen, and how many times
	longest       [2]int
	longestAt     [2]time.Time
	failures      int
	over          []string // the readings over the limit
	firstNonEmpty time.Time
}

func (b *offsBench) thrWatch(ctx context.Context, topic string) (*thrSeen, func()) {
	seen := &thrSeen{lead: map[string]int{}, foll: map[string]int{}}
	var mu sync.Mutex
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			rcs, err := b.adm.DescribeTopicConfigs(ctx, topic)
			var l, f string
			ok := err == nil
			if ok {
				for _, rc := range rcs {
					for _, c := range rc.Configs {
						switch c.Key {
						case "leader.replication.throttled.replicas":
							l = c.MaybeValue()
						case "follower.replication.throttled.replicas":
							f = c.MaybeValue()
						}
					}
				}
			}
			mu.Lock()
			if !ok {
				seen.failures++
			} else {
				seen.readings++
				seen.lead[l]++
				seen.foll[f]++
				for i, v := range []string{l, f} {
					if len(v) > seen.longest[i] {
						seen.longest[i], seen.longestAt[i] = len(v), time.Now()
					}
				}
				if len(l) > thrMax || len(f) > thrMax {
					seen.over = append(seen.over, fmt.Sprintf("%d and %d bytes at %s", len(l), len(f), time.Now().Format("15:04:05.000")))
				}
				if seen.firstNonEmpty.IsZero() && (l != "" || f != "") {
					seen.firstNonEmpty = time.Now()
				}
			}
			mu.Unlock()
			select {
			case <-ctx.Done():
			case <-time.After(20 * time.Millisecond):
			}
		}
	}()
	return seen, func() { <-done }
}

func TestThrottleOfATopicOf2000PartitionsOnARealKafka(t *testing.T) {
	b := offsUp(t)
	// The workstation is limited by its CPU: the brokers are capped, as the other passes do.
	for _, n := range []string{"1", "2", "3", "4"} {
		if out, err := exec.Command("docker", "update", "--cpus", env("KC_BROKER_CPU_CAP", "0.5"), "kc-offsets-n"+n).CombinedOutput(); err != nil {
			t.Fatalf("docker update: %v\n%s", err, out)
		}
	}
	var layout []string
	before := map[int32][]int32{}
	for p := range thrParts {
		r := thrLayout(p)
		before[int32(p)] = r
		layout = append(layout, fmt.Sprintf("%d:%d:%d", r[0], r[1], r[2]))
	}
	began := time.Now()
	b.tool("kafka-topics.sh", "--create", "--topic", thrTopic, "--replica-assignment", strings.Join(layout, ","))
	b.waitSettled("the topic of 2,000 partitions created", thrTopic)
	t.Logf("fact: %d partitions of %s, 3 replicas each, created and settled in %s", thrParts, thrTopic, time.Since(began).Round(time.Second))
	ctx := context.Background()
	recs := make([]*kgo.Record, 0, thrParts)
	for p := range thrParts {
		recs = append(recs, &kgo.Record{Topic: thrTopic, Partition: int32(p), Value: []byte(fmt.Sprintf("record of %d", p))})
	}
	if err := b.prod.ProduceSync(ctx, recs...).FirstErr(); err != nil {
		t.Fatalf("produce: %v", err)
	}

	// What naming the replicas in place of all the partitions that move in one value would take: more than the code
	// and Kafka allow, which is why the job names the lot that moves only.
	from, all := thrFirst()
	moved := thrParts - from
	t.Logf("fact: the job takes the partitions %d to %d (%d moves): one value that named the replicas in place of them would hold %d bytes on the leader side (the code holds a value to %d, Kafka takes %d)",
		from, thrParts-1, moved, all, thrMax, thrKafka)
	if all <= thrMax {
		t.Fatalf("the replicas of %d partitions fit in %d bytes: the test does not prove that the job keeps a value short", moved, all)
	}

	s := start(t, "auth:\n  mode: none\n", offsCluster("banc", offsPlain, offsFastNoStream, "    actions: {enabled: true}\n"))
	c := s.client()
	waitFor(t, "the first reading", 3*time.Minute, func() bool {
		var sum struct {
			Counts struct {
				Partitions int `json:"partitions"`
			} `json:"counts"`
		}
		return c.get("/api/v1/clusters/banc/summary", &sum) == 200 && sum.Counts.Partitions >= thrParts
	})

	// The values of the throttle, read while the job works: in a tight loop through the API of administration, and
	// by kafka-configs.sh every 10 s.
	wctx, stopWatch := context.WithCancel(context.Background())
	seen, waitWatch := b.thrWatch(wctx, thrTopic)
	var mu sync.Mutex
	var tool []thrSample
	toolDone := make(chan struct{})
	go func() {
		defer close(toolDone)
		for wctx.Err() == nil {
			if l, f, err := thrConfigs(thrTopic); err == nil {
				mu.Lock()
				tool = append(tool, thrSample{time.Now(), l, f})
				mu.Unlock()
			}
			select {
			case <-wctx.Done():
			case <-time.After(10 * time.Second):
			}
		}
	}()

	only := make([]int32, 0, moved)
	for p := from; p < thrParts; p++ {
		only = append(only, int32(p))
	}
	move := action{"kind": "placement.move", "from": []int32{1}, "brokers": []int32{2, 3, 4}, "parts": []map[string]any{{"topic": thrTopic, "partitions": only}}}
	job, view := c.startMoves(move)
	started := time.Now()
	t.Logf("fact: the plan counts %d partitions and %d moves", view.Partitions, len(view.Moves))
	if view.Partitions != moved {
		t.Errorf("the plan counts %d partitions, want %d", view.Partitions, moved)
	}
	// A word of the progress every few minutes, for the reader of a log: the replicas still on the broker 1.
	progress := make(chan struct{})
	var progressDone sync.WaitGroup
	progressDone.Add(1)
	defer progressDone.Wait()
	defer close(progress)
	go func() {
		defer progressDone.Done()
		for {
			select {
			case <-progress:
				return
			case <-time.After(3 * time.Minute):
			}
			left := 0
			for k, r := range b.placements(thrTopic) {
				var p int
				fmt.Sscanf(strings.TrimPrefix(k, thrTopic+"/"), "%d", &p)
				if p >= from && slices.Contains(r, 1) {
					left++
				}
			}
			t.Logf("progress: %s after the start of the job, %d partitions of the job are still on the broker 1", time.Since(started).Round(time.Second), left)
		}
	}()
	j := c.waitJob(job, 75*time.Minute)
	took := time.Since(started)
	stopWatch()
	waitWatch()
	<-toolDone
	if j.State != "done" || j.Counts["done"] != moved || len(j.Counts) != 1 {
		t.Fatalf("job %d: %s %+v", job, j.State, j.Counts)
	}
	t.Logf("fact: job %d done in %s: %d moves", job, took.Round(time.Second), moved)

	// The values that were read.
	t.Logf("fact: %d readings of the configuration of the topic by DescribeConfigs while the job worked (%d failed): %d different values on the leader side and %d on the follower side; the longest are %d bytes (leader) and %d bytes (follower); the limit of the code is %d",
		seen.readings, seen.failures, len(seen.lead), len(seen.foll), seen.longest[0], seen.longest[1], thrMax)
	if len(seen.over) > 0 {
		t.Errorf("values over %d bytes: %v", thrMax, seen.over)
	}
	var longestTool [2]int
	mu.Lock()
	for _, s := range tool {
		longestTool[0], longestTool[1] = max(longestTool[0], len(s.leader)), max(longestTool[1], len(s.follower))
	}
	t.Logf("fact: %d readings by kafka-configs --describe: the longest values are %d and %d bytes", len(tool), longestTool[0], longestTool[1])
	mu.Unlock()
	if longestTool[0] > thrMax || longestTool[1] > thrMax {
		t.Errorf("kafka-configs read values of %d and %d bytes, at most %d", longestTool[0], longestTool[1], thrMax)
	}
	// Several lots: the job moves 5 partitions at most out of the broker 1 each time, so the value changes many
	// times; the readings are as many witnesses of it.
	if len(seen.lead) < 20 || len(seen.foll) < 20 {
		t.Errorf("%d and %d different values read: a job made of many lots (%d moves, 5 at most at once) was expected", len(seen.lead), len(seen.foll), moved)
	}
	if seen.longest[0] == 0 || seen.longest[1] == 0 {
		t.Errorf("a throttle never seen on the topic (%d and %d bytes at most)", seen.longest[0], seen.longest[1])
	}
	if seen.longest[0] >= all/4 {
		t.Errorf("the longest value is %d bytes, a quarter of what naming every move would take (%d): the job does not name a lot only", seen.longest[0], all)
	}

	// Every partition of the job left the broker 1 for the one that held none of the three, the replicas of the
	// others stayed, and the other partitions did not move.
	b.waitSettled("the replicas settled after the move", thrTopic)
	after := b.placements(thrTopic)
	for p := range thrParts {
		got := after[partsKey(thrTopic, int32(p))]
		if p < from {
			if !slices.Equal(got, before[int32(p)]) {
				t.Errorf("partition %d was not picked and changed: %v -> %v", p, before[int32(p)], got)
			}
			continue
		}
		want := append(slices.Clone(before[int32(p)][1:]), thrLeft(p))
		if len(got) != 3 || slices.Contains(got, 1) || !slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(want))) {
			t.Errorf("partition %d: %v -> %v, want the brokers %v", p, before[int32(p)], got, want)
		}
	}

	// The throttle is lifted, said by kafka-configs.sh: nothing on the topic, no rate on the brokers.
	l, f, err := thrConfigs(thrTopic)
	if err != nil || l != "" || f != "" {
		t.Errorf("the topic names throttled replicas at the end: %q and %q (%v)", l, f, err)
	}
	for _, id := range []string{"1", "2", "3", "4"} {
		out := b.tool("kafka-configs.sh", "--describe", "--entity-type", "brokers", "--entity-name", id)
		if strings.Contains(out, "replication.throttled.rate") {
			t.Errorf("broker %s keeps a rate at the end:\n%s", id, out)
		}
	}
	t.Logf("fact: at the end kafka-configs --describe says that the topic names no throttled replica and that no broker holds a rate of replication")
}
