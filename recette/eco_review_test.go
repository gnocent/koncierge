//go:build bench

package recette

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// The review of the replay on a real Kafka (step 9 of the v8): what a replay does of the
// transactions of a topic, and of a topic kept by compaction. The oracles are Kafka itself: the
// consumer of Java in read_committed (kafka-console-consumer.sh), and a client of franz-go that
// reads the partitions by itself.

// txClient is a producer with a transactional identifier, which writes to one partition.
func (b *ecoBench) txClient(id string) *kgo.Client {
	b.t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(ecoBroker), kgo.ClientID("recette-eco-tx"), kgo.TransactionalID(id),
		kgo.RecordPartitioner(kgo.ManualPartitioner()), kgo.TransactionTimeout(5*time.Minute))
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(cl.Close)
	return cl
}

// writeIn writes n messages (the value tells the kind) on the partition of a topic in a
// transaction, and ends it: kgo.TryCommit, kgo.TryAbort, or nothing (end nil), the transaction
// staying open.
func (b *ecoBench) writeIn(cl *kgo.Client, topic string, partition int32, kind string, n int, end *kgo.TransactionEndTry) {
	b.t.Helper()
	ctx := context.Background()
	if err := cl.BeginTransaction(); err != nil {
		b.t.Fatal(err)
	}
	for i := range n {
		rec := &kgo.Record{Topic: topic, Partition: partition, Key: fmt.Appendf(nil, "k%d", i), Value: fmt.Appendf(nil, "%s-%d", kind, i)}
		if err := cl.ProduceSync(ctx, rec).FirstErr(); err != nil {
			b.t.Fatalf("write in a transaction: %v", err)
		}
	}
	if end != nil {
		if err := cl.EndTransaction(ctx, *end); err != nil {
			b.t.Fatalf("end a transaction: %v", err)
		}
	}
}

// writePlain writes n messages outside any transaction.
func (b *ecoBench) writePlain(topic string, partition int32, kind string, n int) {
	b.t.Helper()
	for i := range n {
		rec := &kgo.Record{Topic: topic, Partition: partition, Key: fmt.Appendf(nil, "k%d", i), Value: fmt.Appendf(nil, "%s-%d", kind, i)}
		if err := b.prod.ProduceSync(context.Background(), rec).FirstErr(); err != nil {
			b.t.Fatalf("write: %v", err)
		}
	}
}

// javaCommitted reads a partition with the consumer of Java in read_committed, as the tool of
// Kafka does, and gives the values it prints.
func (b *ecoBench) javaCommitted(topic string, partition int32) []string {
	b.t.Helper()
	out := b.kafkaTool("", "kafka-console-consumer.sh", "--topic", topic, "--partition", fmt.Sprint(partition), "--offset", "earliest",
		"--isolation-level", "read_committed", "--timeout-ms", "10000", "--property", "print.value=true")
	var values []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "plain-") || strings.HasPrefix(line, "committed-") || strings.HasPrefix(line, "aborted-") || strings.HasPrefix(line, "pending-") {
			values = append(values, line)
		}
	}
	return values
}

// readUncommitted reads a partition as a consumer does by default, aborted messages included, until
// nothing comes for a few seconds: the end offset is no help, a log may end on the marker of a
// transaction, which a consumer is not given.
func (b *ecoBench) readUncommitted(topic string, partition int32) []string {
	b.t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(ecoBroker), kgo.ClientID("recette-eco-read"),
		kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{topic: {partition: kgo.NewOffset().AtStart()}}))
	if err != nil {
		b.t.Fatal(err)
	}
	defer cl.Close()
	var out []string
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		fetches := cl.PollFetches(ctx)
		cancel()
		seen := 0
		fetches.EachRecord(func(r *kgo.Record) {
			out = append(out, string(r.Value))
			seen++
		})
		if seen == 0 {
			return out
		}
	}
}

func kindCount(values []string, kind string) (n int) {
	for _, v := range values {
		if strings.HasPrefix(v, kind+"-") {
			n++
		}
	}
	return n
}

func valuesOf(recs []*kgo.Record) []string {
	out := make([]string, len(recs))
	for i, r := range recs {
		out[i] = string(r.Value)
	}
	return out
}

func (r *ecoRun) replayTransactions() {
	t, b := r.t, r.b
	t.Logf("--- review: the replay and the transactions")
	commit, abort := kgo.TryCommit, kgo.TryAbort
	b.topic("eco-rp-tx", 2)
	b.topic("eco-rp-tx-dst", 2)
	r.waitTopics("eco-rp-tx", "eco-rp-tx-dst")

	// The partition 0 ends on the marker of a commit, the partition 1 on that of an abort.
	b.writePlain("eco-rp-tx", 0, "plain", 10)
	b.writeIn(b.txClient("eco-tx-a"), "eco-rp-tx", 0, "committed", 5, &commit)
	b.writeIn(b.txClient("eco-tx-b"), "eco-rp-tx", 0, "aborted", 5, &abort)
	b.writePlain("eco-rp-tx", 0, "plain", 3)
	b.writeIn(b.txClient("eco-tx-c"), "eco-rp-tx", 0, "committed", 2, &commit)
	b.writePlain("eco-rp-tx", 1, "plain", 4)
	b.writeIn(b.txClient("eco-tx-d"), "eco-rp-tx", 1, "aborted", 3, &abort)

	// The oracle: what a consumer of Java in read_committed gets of each partition.
	want0, want1 := b.javaCommitted("eco-rp-tx", 0), b.javaCommitted("eco-rp-tx", 1)
	if len(want0) != 20 || len(want1) != 4 || kindCount(want0, "aborted")+kindCount(want1, "aborted") != 0 {
		t.Fatalf("the consumer of Java in read_committed reads %d and %d messages (%d aborted)", len(want0), len(want1), kindCount(want0, "aborted")+kindCount(want1, "aborted"))
	}
	all0 := b.readUncommitted("eco-rp-tx", 0)
	if kindCount(all0, "aborted") != 5 || len(all0) != 25 {
		t.Fatalf("read_uncommitted sees %d messages on the partition 0 (%d aborted)", len(all0), kindCount(all0, "aborted"))
	}

	begin := time.Now()
	id, view := r.startReplay(action{"kind": "topic.replay", "topic": "eco-rp-tx", "target": "eco-rp-tx-dst"})
	took := time.Since(begin)
	if view.Messages != 24 || len(view.Partitions) != 2 || view.Partitions[0].Messages != 20 || view.Partitions[1].Messages != 4 {
		t.Errorf("the preview counts %+v, the consumer of Java in read_committed reads 20 and 4", view)
	}
	job := r.endOf(id)
	if job.State != "done" || job.DoneMessages != 24 {
		t.Errorf("the replay: %+v", job)
	}
	got0, got1 := valuesOf(b.fetch("eco-rp-tx-dst", 0)), valuesOf(b.fetch("eco-rp-tx-dst", 1))
	if len(got0) != 20 || len(got1) != 4 || kindCount(got0, "aborted")+kindCount(got1, "aborted") != 0 {
		t.Errorf("the target holds %d and %d messages (%d aborted)", len(got0), len(got1), kindCount(got0, "aborted")+kindCount(got1, "aborted"))
	}
	for i, v := range want0 {
		if i < len(got0) && got0[i] != v {
			t.Fatalf("message %d of the partition 0: %s, read_committed reads %s", i, got0[i], v)
		}
	}
	t.Logf("fact: a topic with a commit, an abort, plain messages, ending on the marker of a commit (partition 0) or of an abort (partition 1): the preview counts 20 + 4 messages, as the consumer of Java in read_committed reads them, the 8 messages of the aborted transactions are not replayed, no silence is met (preview and start of the job took %v)", took.Round(100*time.Millisecond))

	// --- a transaction still open at the preview: the range stops before it.
	b.topic("eco-rp-open", 1)
	b.topic("eco-rp-open-dst", 1)
	r.waitTopics("eco-rp-open", "eco-rp-open-dst")
	b.writePlain("eco-rp-open", 0, "plain", 5)
	pending := b.txClient("eco-tx-open")
	b.writeIn(pending, "eco-rp-open", 0, "pending", 3, nil)
	waitFor(t, "the end offset of the topic with an open transaction", 30*time.Second, func() bool { return b.total("eco-rp-open") == 8 })
	status, p := r.plan("eco", action{"kind": "topic.replay", "topic": "eco-rp-open", "target": "eco-rp-open-dst"})
	if status != 200 || len(p.Blockers) != 0 {
		t.Fatalf("the preview with an open transaction: %d %+v", status, p.Blockers)
	}
	var v ecoReplayView
	if err := json.Unmarshal(p.After, &v); err != nil || v.Messages != 5 || len(v.Partitions) != 1 || v.Partitions[0].Until != 5 {
		t.Errorf("the preview with an open transaction: %+v %v", v, err)
	}
	warned := false
	for _, n := range p.Warnings {
		warned = warned || (n.Code == "replay_open_transaction" && n.Detail == "0")
	}
	if !warned {
		t.Errorf("no warning for the open transaction: %+v", p.Warnings)
	}
	id, _ = r.startReplay(action{"kind": "topic.replay", "topic": "eco-rp-open", "target": "eco-rp-open-dst"})
	if j := r.endOf(id); j.State != "done" || j.DoneMessages != 5 {
		t.Errorf("the replay with an open transaction: %+v", j)
	}
	if got := valuesOf(b.fetch("eco-rp-open-dst", 0)); len(got) != 5 || kindCount(got, "pending") != 0 {
		t.Errorf("the target holds %v", got)
	}
	// Once it commits, a replay has it all.
	if err := pending.EndTransaction(context.Background(), commit); err != nil {
		t.Fatal(err)
	}
	b.topic("eco-rp-open-dst2", 1)
	r.waitTopics("eco-rp-open-dst2")
	_, view = r.startReplay(action{"kind": "topic.replay", "topic": "eco-rp-open", "target": "eco-rp-open-dst2"})
	if view.Messages != 8 {
		t.Errorf("the preview once the transaction is committed counts %d messages, wanted 8", view.Messages)
	}
	t.Logf("fact: a transaction still open on a real Kafka stops the range at the last stable offset (5 of the 8 messages), the preview warns of it (replay_open_transaction), and the replay once it has committed counts the 8")
}

func (r *ecoRun) replayCompaction() {
	t, b := r.t, r.b
	t.Logf("--- review: the replay of a topic kept by compaction")
	cfg := func(s string) *string { return &s }
	res, err := b.adm.CreateTopic(context.Background(), 1, 1, map[string]*string{
		"cleanup.policy": cfg("compact"), "segment.ms": cfg("500"), "min.cleanable.dirty.ratio": cfg("0.01"),
		"delete.retention.ms": cfg("100"), "min.compaction.lag.ms": cfg("0"),
	}, "eco-rp-compact")
	if err == nil {
		err = res.Err
	}
	if err != nil {
		t.Fatalf("create the compacted topic: %v", err)
	}
	b.topic("eco-rp-compact-dst", 1)
	r.waitTopics("eco-rp-compact", "eco-rp-compact-dst")

	// Four rounds over ten keys, each in a segment of its own, then tombstones, and the last
	// message of the log is a tombstone.
	produce := func(key string, value []byte) {
		rec := &kgo.Record{Topic: "eco-rp-compact", Partition: 0, Key: []byte(key), Value: value}
		if err := b.prod.ProduceSync(context.Background(), rec).FirstErr(); err != nil {
			t.Fatal(err)
		}
	}
	written := 0
	for round := range 4 {
		for k := range 10 {
			produce(fmt.Sprintf("key%d", k), fmt.Appendf(nil, "round%d-key%d", round, k))
			written++
		}
		time.Sleep(900 * time.Millisecond)
	}
	for _, k := range []int{0, 1, 2} {
		produce(fmt.Sprintf("key%d", k), nil)
		written++
	}
	for _, k := range []int{3, 4, 5} {
		produce(fmt.Sprintf("key%d", k), fmt.Appendf(nil, "round4-key%d", k))
		written++
	}
	time.Sleep(900 * time.Millisecond)
	produce("key9", nil)
	written++

	// The cleaner of the broker works when it wakes: wait until the log is smaller and stable.
	var kept int
	waited := time.Now()
	waitFor(t, "the cleaner to compact the topic", 3*time.Minute, func() bool {
		kept = len(b.fetch("eco-rp-compact", 0))
		return kept < written
	})
	time.Sleep(15 * time.Second)
	recs := b.fetch("eco-rp-compact", 0)
	kept = len(recs)
	last := recs[len(recs)-1]
	if last.Value != nil || last.Offset != int64(written-1) {
		t.Errorf("the last message of the log is at %d (wanted %d), value %q", last.Offset, written-1, last.Value)
	}
	holes := int(last.Offset+1) - kept

	status, p := r.plan("eco", action{"kind": "topic.replay", "topic": "eco-rp-compact", "target": "eco-rp-compact-dst"})
	if status != 200 || len(p.Blockers) != 0 {
		t.Fatalf("the preview of a compacted topic: %d %+v", status, p.Blockers)
	}
	var v ecoReplayView
	if err := json.Unmarshal(p.After, &v); err != nil || v.Messages != int64(kept) {
		t.Errorf("the preview counts %d messages, the log holds %d: %v", v.Messages, kept, err)
	}
	id, _ := r.startReplay(action{"kind": "topic.replay", "topic": "eco-rp-compact", "target": "eco-rp-compact-dst"})
	if j := r.endOf(id); j.State != "done" || j.DoneMessages != int64(kept) {
		t.Errorf("the replay of the compacted topic: %+v", j)
	}
	got := b.fetch("eco-rp-compact-dst", 0)
	tombstones := 0
	for _, g := range got {
		if g.Value == nil {
			tombstones++
		}
	}
	if len(got) != kept {
		t.Errorf("the target holds %d messages, the source %d", len(got), kept)
	}
	t.Logf("fact: a topic kept by compaction (cleanup.policy=compact), %d messages written over %v then %d left in the log, %d offsets that are holes, its last message a tombstone at offset %d: the preview counts the %d messages, no silence blocks it, the replay copies them (%d tombstones, a nil value as it was)", written, time.Since(waited).Round(time.Second), kept, holes, last.Offset, kept, tombstones)
}
