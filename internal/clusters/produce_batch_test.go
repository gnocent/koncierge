package clusters

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// produceCluster is a simulated cluster whose production of messages is open.
const produceCluster = "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    actions: {enabled: true, produce: true}\n"

func produceRig(t *testing.T) *rig {
	t.Helper()
	r := rigWith(t, produceCluster)
	r.run(1)
	return r
}

// batchOf is a gesture of messages on orders, each with a key and a value of its own.
func batchOf(n int) actionBody {
	ms := make([]producedMessage, n)
	for i := range ms {
		ms[i] = producedMessage{Key: fmt.Sprintf("cus-%d", 10000+i*7919), Value: fmt.Sprintf(`{"n":%d}`, i), Headers: map[string]string{"trace-id": fmt.Sprint("t", i)}}
	}
	return actionBody{Kind: actProduce, Topic: "orders", Messages: ms}
}

// planAfter is what a plan of a batch says of each message.
type planAfter struct {
	Count      int  `json:"count"`
	Bytes      int  `json:"bytes"`
	Atomic     bool `json:"atomic"`
	Partitions int  `json:"partitions"`
	Messages   []struct {
		Index       int    `json:"index"`
		Key         string `json:"key"`
		Partition   int    `json:"partition"`
		PartitionBy string `json:"partition_by"`
		Size        int    `json:"size"`
		KeySize     int    `json:"key_size"`
		HeaderSize  int    `json:"header_size"`
		Bytes       int    `json:"bytes"`
		Conformity  string `json:"conformity"`
	} `json:"messages"`
}

func (r *rig) afterOf(p planIn) planAfter {
	r.t.Helper()
	var a planAfter
	if err := json.Unmarshal(p.After, &a); err != nil {
		r.t.Fatalf("after: %v: %s", err, p.After)
	}
	return a
}

// Producing is closed until the cluster opens it, on top of its actions, and the summary of the
// cluster says which. The other actions of an open cluster are not touched by it.
func TestProduceIsClosedUnlessTheClusterOpensIt(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(1)
	for _, body := range []actionBody{
		{Kind: actProduce, Topic: "orders", Value: "x"},
		batchOf(2),
	} {
		for _, path := range []string{"plan", "execute"} {
			status, out := r.post("/api/v1/clusters/demo/actions/"+path, body)
			if status != 403 || !strings.Contains(string(out), "produce_actions_disabled") {
				t.Errorf("%s: %d %s", path, status, out)
			}
		}
	}
	if p := r.plan(actionBody{Kind: actTopicCreate, Topic: "fresh", Partitions: 1, Replication: 1}); len(p.Blockers) != 0 {
		t.Errorf("another action of the open cluster: %+v", p)
	}
	var list struct {
		Items []Summary `json:"items"`
	}
	r.get("/api/v1/clusters", &list)
	if list.Items[0].ActionsProduce {
		t.Error("the summary says producing is open")
	}
	o := produceRig(t)
	o.get("/api/v1/clusters", &list)
	if !list.Items[0].ActionsProduce {
		t.Error("the summary does not say producing is open")
	}
	// Nothing was written by the refusals.
	if got := r.lastAuditOrNone(); got != "" {
		t.Errorf("the refusals left an entry in the journal: %s", got)
	}
}

func (r *rig) lastAuditOrNone() string {
	r.t.Helper()
	entries, err := r.server.Store().Audits(r.ctx, 1, 0)
	if err != nil || len(entries) == 0 {
		return ""
	}
	return entries[0].Action
}

// A request that was kept before the cluster closed production is refused when it is approved
// (see the approvals tests); the plan and the execution of a batch are refused by the same door.
// A gesture is 1 to 100 messages, and 1 MiB of encoded bytes (keys, values and headers) in all,
// refused before anything is written.
func TestProduceBatchIsBoundedBeforeAnyWrite(t *testing.T) {
	r := produceRig(t)
	for name, c := range map[string]struct {
		body any
		code string
	}{
		"no message":       {map[string]any{"kind": actProduce, "topic": "orders", "messages": []any{}}, "produce_batch_size"},
		"101 messages":     {batchOf(101), "produce_batch_size"},
		"1 MiB and a byte": {actionBody{Kind: actProduce, Topic: "orders", Messages: []producedMessage{{Value: strings.Repeat("x", maxProducedBytes-1)}, {Value: "yy"}}}, "produce_batch_bytes"},
		"in the headers":   {actionBody{Kind: actProduce, Topic: "orders", Messages: []producedMessage{{Value: "v", Headers: map[string]string{"h": strings.Repeat("x", maxProducedBytes)}}}}, "produce_batch_bytes"},
		"in the key":       {actionBody{Kind: actProduce, Topic: "orders", Messages: []producedMessage{{Key: strings.Repeat("k", maxProducedBytes), Value: "v"}}}, "produce_batch_bytes"},
	} {
		for _, path := range []string{"plan", "execute"} {
			status, out := r.post("/api/v1/clusters/demo/actions/"+path, c.body)
			if status != 400 || !strings.Contains(string(out), c.code) {
				t.Errorf("%s, %s: %d %.200s", name, path, status, out)
			}
		}
	}
	// 100 messages and exactly 1 MiB are allowed.
	exact := actionBody{Kind: actProduce, Topic: "orders", Messages: []producedMessage{{Value: strings.Repeat("x", maxProducedBytes-2)}, {Value: "yy"}}}
	if p := r.plan(exact); len(p.Blockers) != 0 || r.afterOf(p).Bytes != maxProducedBytes {
		t.Errorf("exactly 1 MiB: %+v %s", p.Blockers, p.After)
	}
	if p := r.plan(batchOf(100)); len(p.Blockers) != 0 || r.afterOf(p).Count != 100 {
		t.Errorf("100 messages: %+v", p.Blockers)
	}
	if got := r.lastAuditOrNone(); got != "" {
		t.Errorf("a refusal wrote to the journal: %s", got)
	}
}

// The forms do not mix: a gesture is the messages, or the one message of the first form; the
// header that tells where a message came from is Koncierge's, not typed.
func TestProduceBodyIsOneFormOrTheOther(t *testing.T) {
	r := produceRig(t)
	for name, body := range map[string]actionBody{
		"both forms":               {Kind: actProduce, Topic: "orders", Value: "x", Messages: []producedMessage{{Value: "y"}}},
		"a key and the messages":   {Kind: actProduce, Topic: "orders", Key: "k", Messages: []producedMessage{{Value: "y"}}},
		"messages on another kind": {Kind: actTopicCreate, Topic: "fresh", Partitions: 1, Replication: 1, Messages: []producedMessage{{Value: "y"}}},
	} {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", body); status != 400 {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	for name, body := range map[string]actionBody{
		"in a message":  {Kind: actProduce, Topic: "orders", Messages: []producedMessage{{Value: "ok"}, {Value: "y", Headers: map[string]string{"Koncierge-Produced": "act-1"}}}},
		"in the legacy": {Kind: actProduce, Topic: "orders", Value: "y", Headers: map[string]string{"koncierge-produced": "act-1"}},
	} {
		p := r.plan(body)
		if !p.blockedBy("produce_header_reserved") {
			t.Errorf("%s: %+v", name, p.Blockers)
		}
		if status, _ := r.execute(body, p.Fingerprint, ""); status != 409 {
			t.Errorf("%s: executed with %d", name, status)
		}
	}
	// The blocker says which message, for a list.
	if p := r.plan(actionBody{Kind: actProduce, Topic: "orders", Messages: []producedMessage{{Value: "ok"}, {Value: "y", Headers: map[string]string{"koncierge-produced": "x"}}}}); len(p.Blockers) != 1 || p.Blockers[0].Index == nil || *p.Blockers[0].Index != 1 {
		t.Errorf("the message at fault: %+v", p.Blockers)
	}
}

// The preview says, for each message, the partition as the client will write it (by the key as the
// Java client hashes it, the one chosen, or the client's own choice when nothing decides: no key
// means no promise), the bytes encoded, and that the writing is not atomic.
func TestProduceBatchPreviewSaysWhatWillBeWritten(t *testing.T) {
	r := produceRig(t)
	body := batchOf(3)
	body.Messages = append(body.Messages, producedMessage{Value: "no key here"}) // nothing decides its partition
	p := r.plan(body)
	if len(p.Blockers) != 0 || !p.warns("not_atomic") {
		t.Fatalf("plan: blockers %+v warnings %+v", p.Blockers, p.Warnings)
	}
	a := r.afterOf(p)
	if a.Count != 4 || a.Atomic || a.Partitions != 6 || len(a.Messages) != 4 {
		t.Fatalf("after: %+v", a)
	}
	total := 0
	for i, m := range a.Messages[:3] {
		key := body.Messages[i].Key
		want := kafkaclient.KeyPartition([]byte(key), 6)
		wantSize := len(key) + len(body.Messages[i].Value) + len("trace-id") + len(body.Messages[i].Headers["trace-id"])
		if m.Index != i || m.Partition != want || m.PartitionBy != "key" || m.Bytes != wantSize || m.KeySize != len(key) || m.Size != len(body.Messages[i].Value) || m.HeaderSize != len("trace-id")+len(body.Messages[i].Headers["trace-id"]) || m.Conformity != "none" {
			t.Errorf("message %d: %+v, want partition %d bytes %d", i, m, want, wantSize)
		}
		total += m.Bytes
	}
	if m := a.Messages[3]; m.Partition != -1 || m.PartitionBy != "client" || m.Bytes != len("no key here") {
		t.Errorf("a message with no key: %+v", m)
	}
	total += len("no key here")
	if a.Bytes != total {
		t.Errorf("bytes %d, the messages say %d", a.Bytes, total)
	}
	// A partition chosen holds for all of them, and one that does not exist blocks.
	two := int32(2)
	chosen := body
	chosen.Partition = &two
	for _, m := range r.afterOf(r.plan(chosen)).Messages {
		if m.Partition != 2 || m.PartitionBy != "chosen" {
			t.Errorf("chosen: %+v", m)
		}
	}
	nine := int32(9)
	chosen.Partition = &nine
	if !r.plan(chosen).blockedBy("unknown_partition") {
		t.Error("a partition that does not exist is not blocked")
	}
}

// The fingerprint covers the whole batch: one more byte in any message, another order or one message
// more makes the preview stale, and so does a partition added to the topic.
func TestProduceBatchFingerprintCoversTheWholeBatch(t *testing.T) {
	r := produceRig(t)
	body := batchOf(5)
	p := r.plan(body)
	other := func(edit func(b *actionBody)) actionBody {
		b := batchOf(5)
		edit(&b)
		return b
	}
	for name, b := range map[string]actionBody{
		"a value":   other(func(b *actionBody) { b.Messages[4].Value += " " }),
		"a key":     other(func(b *actionBody) { b.Messages[2].Key += "x" }),
		"a header":  other(func(b *actionBody) { b.Messages[3].Headers["trace-id"] = "other" }),
		"the order": other(func(b *actionBody) { b.Messages[0], b.Messages[1] = b.Messages[1], b.Messages[0] }),
		"one more":  other(func(b *actionBody) { b.Messages = append(b.Messages, producedMessage{Value: "z"}) }),
	} {
		if fp := r.plan(b).Fingerprint; fp == p.Fingerprint {
			t.Errorf("%s does not change the fingerprint", name)
		}
		if status, out := r.execute(b, p.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_stale") {
			t.Errorf("%s: executed with %d %s", name, status, out)
		}
	}
	if fp := r.plan(batchOf(5)).Fingerprint; fp != p.Fingerprint {
		t.Error("the same batch has two fingerprints")
	}
	// A partition more on the topic moves where the keys go: the preview is stale.
	if status, out := r.post("/api/v1/clusters/demo/actions/execute", executeBody{actionBody: actionBody{Kind: actTopicPartitions, Topic: "orders", Partitions: 8}, Fingerprint: r.plan(actionBody{Kind: actTopicPartitions, Topic: "orders", Partitions: 8}).Fingerprint}); status != 200 {
		t.Fatalf("partitions: %d %s", status, out)
	}
	r.run(2)
	if status, out := r.execute(body, p.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_stale") {
		t.Errorf("after a partition added: %d %s", status, out)
	}
}

// A batch is written whole once previewed, to the partitions the preview said, and the journal keeps
// the key, the size and the digest of each message, and no content.
func TestProduceBatchIsWrittenWhereThePreviewSaid(t *testing.T) {
	r := produceRig(t)
	body := batchOf(4)
	p := r.plan(body)
	a := r.afterOf(p)
	status, out := r.execute(body, p.Fingerprint, "")
	if status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	for i, m := range a.Messages {
		var page pageOut
		r.get(fmt.Sprintf("/api/v1/clusters/demo/topics/orders/messages?partition=%d&value=%s&limit=50", m.Partition, url.QueryEscape(fmt.Sprintf(`"n":%d`, i))), &page)
		if len(page.Items) != 1 || page.Items[0].Key.Text != body.Messages[i].Key || page.Items[0].Headers["trace-id"] != body.Messages[i].Headers["trace-id"] {
			t.Errorf("message %d not read back on partition %d: %+v", i, m.Partition, page.Items)
		}
	}
	var trail store.AuditEntry
	entries, _ := r.server.Store().AuditsOf(r.ctx, "demo/", 10, 0)
	for _, e := range entries {
		if e.Action == "action.message.produce" {
			trail = e
		}
	}
	// The journal says the place and the sizes of each message. No rule of the masking aims at orders: it keeps the key and the digest
	// of each message (26-X2; see produce_journal_test.go for a masked topic).
	for _, want := range []string{`"key_size"`, `"partition_by"`, `"count":4`} {
		if !strings.Contains(string(trail.Details), want) {
			t.Errorf("the journal lacks %s: %s", want, trail.Details)
		}
	}
	for _, want := range []string{`"key":"cus-10000"`, `"sha256":"` + hexSum(`{"n":0}`)} {
		if !strings.Contains(string(trail.Details), want) {
			t.Errorf("the journal lacks %s: %s", want, trail.Details)
		}
	}
	if strings.Contains(string(trail.Details), `{\"n\":1}`) || strings.Contains(string(trail.Details), `"n":1}`) {
		t.Errorf("the journal holds a content: %s", trail.Details)
	}
}

// A message that the topic would refuse is blocked at the preview, with its own reason: the limit that
// the topic sets, and the header of the batch that goes round the message.
func TestProduceBatchBlocksTheMessageThatTheTopicRefuses(t *testing.T) {
	r := produceRig(t)
	limit := "1000"
	conf := actionBody{Kind: actTopicConfig, Topic: "orders", Config: map[string]*string{"max.message.bytes": &limit}}
	r.apply(conf)
	r.run(2)
	// The biggest value whose batch, counted as Kafka counts it (the header of the batch, the framing of the record and the
	// header of Koncierge: see batchBytes), is at the limit: it was 1000 minus the header of the batch alone before 26-R4.
	n := 1000
	for ; batchBytes(source.Record{Value: []byte(strings.Repeat("x", n))}) > 1000; n-- {
	}
	fits := strings.Repeat("x", n)
	p := r.plan(actionBody{Kind: actProduce, Topic: "orders", Messages: []producedMessage{{Value: "small"}, {Value: fits}, {Value: fits + "x"}}})
	if len(p.Blockers) != 1 || p.Blockers[0].Code != "message_too_large" || p.Blockers[0].Index == nil || *p.Blockers[0].Index != 2 {
		t.Fatalf("blockers: %+v", p.Blockers)
	}
	if !strings.Contains(p.Blockers[0].Detail, "1000") || !strings.Contains(string(p.After), `"max_message_bytes":1000`) {
		t.Errorf("the reason: %+v %s", p.Blockers[0], p.After)
	}
	if status, _ := r.execute(actionBody{Kind: actProduce, Topic: "orders", Messages: []producedMessage{{Value: "small"}, {Value: fits}, {Value: fits + "x"}}}, p.Fingerprint, ""); status != 409 {
		t.Errorf("executed with %d", status)
	}
}
