//go:build bench

package recette

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"

	"koncierge/internal/kafkaclient"
)

// The production of a gesture of several messages (message.produce with `messages`, the 26-3 of the v26) on the real broker
// of the mini-bench banc-consoles/eco, played by TestEcosystemWritesOfTheV14 (it needs the cluster to open actions.produce):
//   - a gesture of messages with keys: the partition that the preview announces for each is the one where a consumer of
//     franz-go, a client of its own, reads it at the offset that the answer gives; the header koncierge-produced carries the
//     number of the entry of the journal (act-<id>), the same on each message, and the headers typed are kept;
//   - a real partial failure: a message larger than the max.message.bytes of its topic in the middle of a gesture, the
//     limit having been set on the topic behind the back of Koncierge (a cluster that reads the configuration of its topics
//     once an hour does not know it, so the preview cannot refuse: it is the broker that does). The answer is 200 with the
//     warning partial_write, the messages written are where it says, the one refused is nowhere in Kafka, the journal says
//     "partial". A cluster that has read the limit refuses the same gesture at the preview (message_too_large), before
//     anything is written.
//
// The approval of a gesture is played by recette/gov_test.go (TestGovernanceOnARealKafka), where the masking is.

// v26Topics are the topics of the bench that these trials write, with their partitions.
var v26Topics = map[string]int32{"v26-batch": 6, "v26-partial": 3}

// v26Cluster is a cluster of the bench that reads the configuration of its topics once an hour: what is set on a
// topic by another client is not known to it before. Production is open.
func v26Cluster(id string) string {
	return fmt.Sprintf(`  - id: %s
    name: %s
    bootstrap: [%s]
    collect: {topology_interval: 2s, offsets_interval: 2s, config_interval: 1h}
    actions: {enabled: true, produce: true}
`, id, id, ecoBroker)
}

// v26Shown is what the preview of a gesture says of it.
type v26Shown struct {
	Count      int    `json:"count"`
	Atomic     bool   `json:"atomic"`
	Partitions int    `json:"partitions"`
	Header     string `json:"header"`
	Messages   []struct {
		Index       int    `json:"index"`
		Partition   int    `json:"partition"`
		PartitionBy string `json:"partition_by"`
	} `json:"messages"`
}

// v26Done is the answer to the execution of a gesture.
type v26Done struct {
	Result struct {
		Status   string `json:"status"`
		Total    int    `json:"total"`
		Written  int    `json:"written"`
		Refused  int    `json:"refused"`
		Unknown  int    `json:"unknown"`
		Messages []struct {
			Index     int    `json:"index"`
			State     string `json:"state"`
			Partition *int32 `json:"partition"`
			Offset    *int64 `json:"offset"`
			Error     string `json:"error"`
		} `json:"messages"`
	} `json:"result"`
	Warning *actionNote `json:"warning"`
}

// v26Gesture is a gesture of messages on a topic: the keys, the values and, on each, a header typed.
func v26Gesture(topic string, keys, values []string) action {
	msgs := make([]map[string]any, len(keys))
	for i := range keys {
		msgs[i] = map[string]any{"key": keys[i], "value": values[i], "headers": map[string]string{"trace-id": "t" + strconv.Itoa(i)}}
	}
	return action{"kind": "message.produce", "topic": topic, "messages": msgs}
}

// v26Entry is the number of the entry of the journal that a gesture on a topic left, with its details.
func (r *ecoRun) v26Entry(cluster, name, topic string) (int64, string) {
	r.t.Helper()
	var trail []struct {
		ID      int64           `json:"id"`
		Action  string          `json:"action"`
		Target  string          `json:"target"`
		Details json.RawMessage `json:"details"`
	}
	r.getJSON("/api/v1/audit?cluster="+cluster+"&limit=500", &trail)
	for _, e := range trail {
		if e.Action == name && strings.Contains(e.Target, topic) {
			return e.ID, string(e.Details)
		}
	}
	r.t.Fatalf("no entry %s on %s in the journal of %s", name, topic, cluster)
	return 0, ""
}

// v26RecordAt is the record that Kafka holds at an offset of a partition, read by a client of the test.
func (r *ecoRun) v26RecordAt(topic string, partition int32, offset int64) *kgo.Record {
	r.t.Helper()
	for _, rec := range r.b.fetch(topic, partition) {
		if rec.Offset == offset {
			return rec
		}
	}
	return nil
}

// v26Checked says what is wrong with a record that Koncierge wrote: its key, its value, the header typed and the header
// that Koncierge adds, which carries the entry of the journal, once.
func v26Checked(rec *kgo.Record, key, value, trace string, entry int64) []string {
	var bad []string
	if rec == nil {
		return []string{"no record at the place the answer gave"}
	}
	if string(rec.Key) != key || string(rec.Value) != value {
		bad = append(bad, fmt.Sprintf("key %q value %.40q, wanted %q and %.40q", rec.Key, rec.Value, key, value))
	}
	produced, traces := 0, 0
	for _, h := range rec.Headers {
		switch h.Key {
		case "koncierge-produced":
			produced++
			if string(h.Value) != "act-"+strconv.FormatInt(entry, 10) {
				bad = append(bad, fmt.Sprintf("koncierge-produced is %q, wanted act-%d", h.Value, entry))
			}
		case "trace-id":
			traces++
			if string(h.Value) != trace {
				bad = append(bad, fmt.Sprintf("trace-id is %q, wanted %q", h.Value, trace))
			}
		}
	}
	if produced != 1 || traces != 1 {
		bad = append(bad, fmt.Sprintf("%d headers koncierge-produced and %d trace-id, wanted one of each", produced, traces))
	}
	return bad
}

// batchProduction plays the two trials of the file's comment, on the topics of v26Topics.
func (r *ecoRun) batchProduction() {
	t, b := r.t, r.b
	t.Logf("--- v26: a gesture of several messages")

	// --- the partition that the preview announces is the one where a consumer reads
	keys := []string{"cus-10492", "cus-20311", "cus-10492", "cus-77001", "cus-31337", "cus-58213"}
	values := make([]string, len(keys))
	for i := range values {
		values[i] = fmt.Sprintf(`{"n":%d,"customer":"%s"}`, i, keys[i])
	}
	gesture := v26Gesture("v26-batch", keys, values)
	status, p := r.plan("eco", gesture)
	if status != 200 || len(p.Blockers) != 0 {
		t.Fatalf("the preview of the gesture: %d, blocked by %+v", status, p.Blockers)
	}
	var shown v26Shown
	if err := json.Unmarshal(p.After, &shown); err != nil {
		t.Fatalf("the preview of the gesture: %v: %s", err, p.After)
	}
	notAtomic := false
	for _, w := range p.Warnings {
		notAtomic = notAtomic || w.Code == "not_atomic"
	}
	if shown.Count != len(keys) || shown.Atomic || !notAtomic || shown.Header != "koncierge-produced" || shown.Partitions != int(v26Topics["v26-batch"]) || len(shown.Messages) != len(keys) {
		t.Errorf("the preview says %+v, warnings %+v", shown, p.Warnings)
	}
	for _, m := range shown.Messages {
		if m.PartitionBy != "key" {
			t.Errorf("the message %d goes to a partition %s, not by its key", m.Index, m.PartitionBy)
		}
	}
	if shown.Messages[0].Partition != shown.Messages[2].Partition {
		t.Errorf("the same key goes to the partitions %d and %d", shown.Messages[0].Partition, shown.Messages[2].Partition)
	}
	status, raw := r.execute("eco", gesture, p)
	var done v26Done
	if status != 200 || json.Unmarshal(raw, &done) != nil || done.Warning != nil || done.Result.Status != "written" || done.Result.Written != len(keys) {
		t.Fatalf("the execution of the gesture: %d %s", status, raw)
	}
	entry, details := r.v26Entry("eco", "action.message.produce", "v26-batch")
	spread := map[int]bool{}
	for i, m := range done.Result.Messages {
		if m.State != "written" || m.Partition == nil || m.Offset == nil {
			t.Errorf("the message %d: %+v", i, m)
			continue
		}
		spread[int(*m.Partition)] = true
		if int(*m.Partition) != shown.Messages[i].Partition {
			t.Errorf("the message %d: the preview said the partition %d, the answer says %d", i, shown.Messages[i].Partition, *m.Partition)
		}
		// The consumer reads the message where the answer says, at the partition that the preview announced.
		for _, bad := range v26Checked(r.v26RecordAt("v26-batch", int32(shown.Messages[i].Partition), *m.Offset), keys[i], values[i], "t"+strconv.Itoa(i), entry) {
			t.Errorf("the message %d at %d/%d: %s", i, shown.Messages[i].Partition, *m.Offset, bad)
		}
	}
	if n := b.total("v26-batch"); n != int64(len(keys)) {
		t.Errorf("v26-batch holds %d messages, %d were written", n, len(keys))
	}
	if strings.Contains(details, `"customer"`) {
		t.Errorf("the journal of the gesture holds a value: %s", details)
	}
	// No rule of the masking aims at v26-batch, so (26-X2) the journal keeps the key typed and the digest of each value, with the place
	// and the sizes, and never a value.
	for i, k := range keys {
		if !strings.Contains(details, `"key":"`+k+`"`) {
			t.Errorf("the journal of the gesture lacks the key %q: %s", k, details)
		}
		sum := sha256.Sum256([]byte(values[i]))
		if !strings.Contains(details, `"sha256":"`+hex.EncodeToString(sum[:])+`"`) {
			t.Errorf("the journal of the gesture lacks the digest of the value of message %d: %s", i, details)
		}
	}
	if strings.Contains(details, "content_withheld") {
		t.Errorf("the journal of a topic that no rule masks says its content is withheld: %s", details)
	}
	t.Logf("fact: a gesture of %d messages with keys (one key twice) on v26-batch (%d partitions): the preview announced the partitions %v, a consumer of franz-go reads each message there at the offset of the answer, with koncierge-produced=act-%d on every one and the header typed; the preview says it is not atomic", len(keys), shown.Partitions, v26Partitions(shown), entry)

	r.partialProduction()
}

func v26Partitions(s v26Shown) []int {
	out := make([]int, len(s.Messages))
	for i, m := range s.Messages {
		out[i] = m.Partition
	}
	return out
}

// partialProduction writes a gesture that Kafka takes in part, then shows that a cluster that knows the limit refuses it.
func (r *ecoRun) partialProduction() {
	t, b := r.t, r.b
	const topic, parts = "v26-partial", 3
	t.Logf("--- v26: a gesture that Kafka takes in part")

	// The keys are placed by the partitioner that the preview announces: the big message is alone on its partition (a
	// batch that the broker refuses fails whole, and the other messages must not be in it), the others are on the two others.
	keyOn := func(partition int, tag string) string {
		for i := 0; ; i++ {
			if key := fmt.Sprintf("%s-%d", tag, i); kafkaclient.KeyPartition([]byte(key), parts) == partition {
				return key
			}
		}
	}
	keys := []string{keyOn(0, "a"), keyOn(1, "b"), keyOn(2, "big"), keyOn(0, "d"), keyOn(1, "e")}
	const refusedAt = 2
	// The big value must not compress: the producer compresses its batches (snappy), and the broker measures the batch as
	// it arrives, so 5,000 times the same letter would pass under a limit of 2,000 bytes.
	noise := make([]byte, 5000)
	for i, seed := 0, uint32(20261121); i < len(noise); i++ {
		seed = seed*1664525 + 1013904223
		noise[i] = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ-_"[seed>>26]
	}
	values := []string{`{"n":0}`, `{"n":1}`, `{"big":"` + string(noise) + `"}`, `{"n":3}`, `{"n":4}`}
	gesture := v26Gesture(topic, keys, values)

	// The topic is known to both clusters, with the configuration that it has: the limit is set after that, by a client of the
	// test, and the cluster that reads its configurations once an hour does not know it.
	waitFor(t, "Koncierge to know "+topic, 60*time.Second, func() bool {
		return r.c.get(r.cpath("eco", "/topics/"+topic), nil) == 200 && r.c.get(r.cpath("eco-batch", "/topics/"+topic), nil) == 200
	})
	time.Sleep(5 * time.Second) // the readings of the configuration are those of the first capture of the topic
	limit := "2000"
	if err := alterErr(b.adm.AlterTopicConfigs(context.Background(), []kadm.AlterConfig{{Op: kadm.SetConfig, Name: "max.message.bytes", Value: &limit}}, topic)); err != nil {
		t.Fatalf("max.message.bytes on %s: %v", topic, err)
	}
	var seen struct {
		Config map[string]string `json:"config"`
	}
	r.getJSON(r.cpath("eco-batch", "/topics/"+topic), &seen)
	if _, known := seen.Config["max.message.bytes"]; known {
		t.Fatalf("eco-batch already knows the limit of %s (%v): it reads the configurations once an hour, the preview would refuse the message", topic, seen.Config)
	}

	status, p := r.plan("eco-batch", gesture)
	if status != 200 || len(p.Blockers) != 0 {
		t.Fatalf("the preview of the gesture that nothing yet refuses: %d, blocked by %+v", status, p.Blockers)
	}
	var shown v26Shown
	if err := json.Unmarshal(p.After, &shown); err != nil || len(shown.Messages) != len(keys) {
		t.Fatalf("the preview of the gesture: %v: %s", err, p.After)
	}
	status, raw := r.execute("eco-batch", gesture, p)
	var done v26Done
	if status != 200 || json.Unmarshal(raw, &done) != nil {
		t.Fatalf("the execution of a gesture that Kafka takes in part: %d %s", status, raw)
	}
	res := done.Result
	if done.Warning == nil || done.Warning.Code != "partial_write" || res.Status != "partial" || res.Total != len(keys) || res.Written != len(keys)-1 || res.Refused != 1 || res.Unknown != 0 || len(res.Messages) != len(keys) {
		t.Fatalf("the answer: %s", raw)
	}
	entry, details := r.v26Entry("eco-batch", "action.partial.message.produce", topic)
	offsets := map[int32][]int64{}
	for i, m := range res.Messages {
		if i == refusedAt {
			if m.State != "refused" || m.Offset != nil || !strings.Contains(m.Error, "MESSAGE_TOO_LARGE") {
				t.Errorf("the message %d, the one larger than the limit: %+v", i, m)
			}
			continue
		}
		if m.State != "written" || m.Partition == nil || m.Offset == nil {
			t.Errorf("the message %d: %+v", i, m)
			continue
		}
		if int(*m.Partition) != shown.Messages[i].Partition {
			t.Errorf("the message %d: the preview said the partition %d, the answer says %d", i, shown.Messages[i].Partition, *m.Partition)
		}
		offsets[*m.Partition] = append(offsets[*m.Partition], *m.Offset)
		for _, bad := range v26Checked(r.v26RecordAt(topic, *m.Partition, *m.Offset), keys[i], values[i], "t"+strconv.Itoa(i), entry) {
			t.Errorf("the message %d at %d/%d: %s", i, *m.Partition, *m.Offset, bad)
		}
	}
	// What Kafka holds: the four written, the big one nowhere, and nothing on the partition that was to take it.
	if n := b.total(topic); n != int64(len(keys)-1) {
		t.Errorf("%s holds %d messages, the answer says %d written", topic, n, len(keys)-1)
	}
	if recs := b.fetch(topic, 2); len(recs) != 0 {
		t.Errorf("the partition 2 of %s holds %d records, the message larger than the limit was alone on it", topic, len(recs))
	}
	for part, offs := range offsets {
		if len(offs) == 2 && offs[0] >= offs[1] {
			t.Errorf("the two messages of the partition %d are written out of order: %v", part, offs)
		}
	}
	for _, want := range []string{`"state":"partial"`, `"partial_write"`, "MESSAGE_TOO_LARGE", `"refused":1`} {
		if !strings.Contains(details, want) {
			t.Errorf("the entry %d of the journal lacks %s: %s", entry, want, details)
		}
	}
	if strings.Contains(details, "xxxxxxxxxx") {
		t.Errorf("the journal holds the value of the message that was refused")
	}
	t.Logf("fact: a gesture of %d messages on %s (max.message.bytes set to %s behind the back of Koncierge, a message of %d bytes in the middle): 200, warning partial_write (%s), %d written at the offsets the answer gives and read there by a consumer, the refused one says %q and is nowhere in Kafka; the journal entry %d says partial",
		len(keys), topic, limit, len(values[refusedAt]), done.Warning.Detail, res.Written, res.Messages[refusedAt].Error, entry)

	// A cluster that has read the limit refuses it at the preview, and the execution of that preview is refused too.
	var blocked actionPlan
	waitFor(t, "the cluster that reads the configurations every 2 s to know the limit", 60*time.Second, func() bool {
		status, blocked = r.plan("eco", gesture)
		return status == 200 && blocked.blockedBy("message_too_large")
	})
	var notes []string
	for _, n := range blocked.Blockers {
		notes = append(notes, n.Code+": "+n.Detail)
	}
	if status, raw := r.execute("eco", gesture, blocked); status != 409 || v14ErrorCode(raw) != "plan_blocked" {
		t.Errorf("the execution of a gesture that the preview refuses: %d %s", status, raw)
	}
	if n := b.total(topic); n != int64(len(keys)-1) {
		t.Errorf("a gesture refused at the preview wrote: %s holds %d messages", topic, n)
	}
	t.Logf("fact: the cluster that has read the limit refuses the same gesture at the preview (%s) and the execution is a 409 plan_blocked, nothing written", strings.Join(notes, "; "))
}
