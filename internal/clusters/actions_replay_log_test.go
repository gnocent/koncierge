package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/replay"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// What a replay reads of the log of a partition: the transactions, the silences, what the
// retention takes (step 9, review).

// txWriter writes on a partition of a fake broker, plain or inside a transaction that
// it commits, aborts or leaves open.
type txWriter struct {
	t      *testing.T
	addrs  []string
	plain  *kgo.Client
	topic  string
	part   int32
	serial int
}

func (r *rig) writerOn(fc *kfake.Cluster, topic string, part int32) *txWriter {
	r.t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(cl.Close)
	return &txWriter{t: r.t, addrs: fc.ListenAddrs(), plain: cl, topic: topic, part: part}
}

func (w *txWriter) records(prefix string, n int) []*kgo.Record {
	out := make([]*kgo.Record, n)
	for i := range out {
		w.serial++
		out[i] = &kgo.Record{Topic: w.topic, Partition: w.part, Key: fmt.Appendf(nil, "k%d", w.serial), Value: fmt.Appendf(nil, "%s-%d", prefix, w.serial)}
	}
	return out
}

// write writes n plain messages.
func (w *txWriter) write(prefix string, n int) {
	w.t.Helper()
	if err := w.plain.ProduceSync(context.Background(), w.records(prefix, n)...).FirstErr(); err != nil {
		w.t.Fatal(err)
	}
}

// commit, abort and open write n messages in a transaction of their own, and end it
// that way. The producer of the open one is given back, to end it later.
func (w *txWriter) commit(prefix string, n int) { w.transaction(prefix, n, kgo.TryCommit, true) }
func (w *txWriter) abort(prefix string, n int)  { w.transaction(prefix, n, kgo.TryAbort, true) }
func (w *txWriter) open(prefix string, n int) *kgo.Client {
	return w.transaction(prefix, n, kgo.TryCommit, false)
}

func (w *txWriter) transaction(prefix string, n int, end kgo.TransactionEndTry, ended bool) *kgo.Client {
	w.t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(w.addrs...), kgo.TransactionalID(fmt.Sprintf("tx-%s-%d", prefix, w.serial)), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	if err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(cl.Close)
	ctx := context.Background()
	if err := cl.BeginTransaction(); err != nil {
		w.t.Fatal(err)
	}
	if err := cl.ProduceSync(ctx, w.records(prefix, n)...).FirstErr(); err != nil {
		w.t.Fatal(err)
	}
	if ended {
		if err := cl.EndTransaction(ctx, end); err != nil {
			w.t.Fatal(err)
		}
	}
	return cl
}

// values lists the values of the messages of a partition of the target, in order.
func (r *rig) values(topic string, partition int32) []string {
	r.t.Helper()
	var out []string
	for _, rec := range r.log(topic, partition) {
		out = append(out, string(rec.Value))
	}
	return out
}

func startsWith(values []string, prefix string) (n int) {
	for _, v := range values {
		if strings.HasPrefix(v, prefix) {
			n++
		}
	}
	return n
}

// A transaction that was aborted holds no message: the replay of a topic does not
// bring them back.
func TestAReplayLeavesOutTheMessagesOfAnAbortedTransaction(t *testing.T) {
	r, fc := replayRig(t, "")
	if err := r.c.src.TopicCreate(r.ctx, "u", 3, 1, nil); err != nil {
		t.Fatal(err)
	}
	w := r.writerOn(fc, "t", 0)
	w.write("plain", 5)
	w.abort("aborted", 4)
	w.write("plain", 5)
	w.commit("committed", 3)
	r.run(2)

	body := actionBody{Kind: actTopicReplay, Topic: "t", Target: "u", Only: []int32{0}}
	p := r.plan(body)
	if v := p.replayView(t); len(p.Blockers) != 0 || v.Messages != 13 {
		t.Fatalf("plan: %+v %+v", p.Blockers, v)
	}
	job := r.drain(r.startReplay(body))
	if job.State != store.ReplayDone || job.DoneMessages != 13 {
		t.Fatalf("job: %+v", job)
	}
	got := r.values("u", 0)
	if len(got) != 13 || startsWith(got, "aborted") != 0 || startsWith(got, "committed") != 3 || startsWith(got, "plain") != 10 {
		t.Errorf("target: %v", got)
	}
}

// A transaction still open at the preview is not in the range: the range stops where the
// last stable offset stands, the preview says so, and what the transaction writes
// afterwards is no part of this replay.
func TestAReplayStopsBeforeATransactionThatIsStillOpen(t *testing.T) {
	r, fc := replayRig(t, "")
	if err := r.c.src.TopicCreate(r.ctx, "u", 3, 1, nil); err != nil {
		t.Fatal(err)
	}
	w := r.writerOn(fc, "t", 0)
	w.write("plain", 5)
	pending := w.open("pending", 3)
	w.t.Cleanup(func() { pending.Close() })
	r.run(2)

	body := actionBody{Kind: actTopicReplay, Topic: "t", Target: "u", Only: []int32{0}}
	p := r.plan(body)
	v := p.replayView(t)
	if len(p.Blockers) != 0 || v.Messages != 5 || len(v.Partitions) != 1 || v.Partitions[0].Until != 5 {
		t.Fatalf("plan: %+v %+v", p.Blockers, v)
	}
	if got := p.warning("replay_open_transaction"); got != "0" {
		t.Errorf("no warning for the open transaction: %q %+v", got, p.Warnings)
	}
	job := r.drain(r.startReplay(body))
	if job.State != store.ReplayDone || job.DoneMessages != 5 {
		t.Fatalf("job: %+v", job)
	}
	if got := r.values("u", 0); len(got) != 5 || startsWith(got, "plain") != 5 {
		t.Errorf("target: %v", got)
	}

	// Once the transaction is over, another replay has all of it.
	if err := pending.EndTransaction(r.ctx, kgo.TryCommit); err != nil {
		t.Fatal(err)
	}
	p = r.plan(actionBody{Kind: actTopicReplay, Topic: "t", Target: "u", Only: []int32{0}})
	if v := p.replayView(t); v.Messages != 8 || p.warning("replay_open_transaction") != "" {
		t.Errorf("after the commit: %+v %+v", v, p.Warnings)
	}
}

// A log that ends on the marker of a transaction has its end read: the marker is read
// and holds no message, so there is no silence to wait for.
func TestAReplayOfALogThatEndsOnACommitHasNoSilence(t *testing.T) {
	r, fc := replayRig(t, "")
	if err := r.c.src.TopicCreate(r.ctx, "u", 3, 1, nil); err != nil {
		t.Fatal(err)
	}
	w := r.writerOn(fc, "t", 0)
	w.write("plain", 10)
	w.commit("committed", 2)
	r.run(2)

	// A silence is a poll that came back empty after its wait: counted where it happens, not
	// measured in time, which the speed of the machine decides as much as the silence does.
	silences := kafkaclient.Silences()
	body := actionBody{Kind: actTopicReplay, Topic: "t", Target: "u", Only: []int32{0}}
	p := r.plan(body)
	if v := p.replayView(t); len(p.Blockers) != 0 || v.Messages != 12 {
		t.Fatalf("plan: %+v %+v", p.Blockers, v)
	}
	if p.warns("replay_scan_idle") {
		t.Error("the plan met a silence")
	}
	job := r.drain(r.startReplay(body))
	if job.State != store.ReplayDone || job.DoneMessages != 12 || len(r.values("u", 0)) != 12 {
		t.Fatalf("job: %+v", job)
	}
	if n := kafkaclient.Silences() - silences; n != 0 {
		t.Errorf("the plan and the replay waited for %d silences", n)
	}
}

// stalling is a source whose reads go quiet at an offset, and stay so, as a leader that is
// elected again or a slow broker does: nothing at or after it ever comes.
type stalling struct {
	source.Source
	after int
}

func (s stalling) stall(inner func(context.Context, string, int32, int64, func(source.Record) bool) error) func(context.Context, string, int32, int64, func(source.Record) bool) error {
	return func(ctx context.Context, topic string, partition int32, from int64, fn func(source.Record) bool) error {
		stalled := false
		err := inner(ctx, topic, partition, from, func(rec source.Record) bool {
			if rec.Offset >= int64(s.after) {
				stalled = true
				return false
			}
			return fn(rec)
		})
		if err == nil && stalled {
			return kafkaclient.ErrScanIdle
		}
		return err
	}
}

func (s stalling) Scan(ctx context.Context, topic string, partition int32, from int64, fn func(source.Record) bool) error {
	return s.stall(s.Source.Scan)(ctx, topic, partition, from, fn)
}

func (s stalling) ScanCommitted(ctx context.Context, topic string, partition int32, from int64, fn func(source.Record) bool) error {
	return s.stall(s.Source.ScanCommitted)(ctx, topic, partition, from, fn)
}

// ScanCommittedTo stalls as ScanCommitted does: a replay job reads with it.
func (s stalling) ScanCommittedTo(ctx context.Context, topic string, partition int32, from, stable int64, fn func(source.Record) bool) error {
	return s.stall(func(ctx context.Context, topic string, partition int32, from int64, fn func(source.Record) bool) error {
		return s.Source.ScanCommittedTo(ctx, topic, partition, from, stable, fn)
	})(ctx, topic, partition, from, fn)
}

// A silence is never the end of a partition. A preview whose read went quiet before the end
// of the range cannot count it: it is blocked, and says which partitions.
func TestAPreviewWhoseReadWentQuietCannotCountTheRange(t *testing.T) {
	r, fc := replayRig(t, "")
	fill(t, fc, "t", 3, 30)
	if err := r.c.src.TopicCreate(r.ctx, "u", 3, 1, nil); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	good := r.c.src
	r.c.src = stalling{Source: good, after: 10}
	p := r.plan(actionBody{Kind: actTopicReplay, Topic: "t", Target: "u"})
	detail, blocked := p.blocker("replay_incomplete")
	if !blocked || detail != "0, 1, 2" {
		t.Fatalf("blockers: %+v", p.Blockers)
	}
	if p.warns("replay_scan_idle") {
		t.Error("the silence is a warning that goes on")
	}
	// The same range, read to its end, is counted.
	r.c.src = good
	if p = r.plan(actionBody{Kind: actTopicReplay, Topic: "t", Target: "u"}); len(p.Blockers) != 0 || p.replayView(t).Messages != 90 {
		t.Errorf("plan: %+v", p.Blockers)
	}
}

// A job whose read goes quiet before the end of its range does not take the silence for the
// end: what it read is replayed, then the lots that read nothing fail, and after three the
// job waits for an operator, the rest of the range still to do.
func TestAJobWhoseReadWentQuietWaitsAndIsNotDone(t *testing.T) {
	r, fc := replayRig(t, "")
	fill(t, fc, "t", 3, 30)
	if err := r.c.src.TopicCreate(r.ctx, "u", 3, 1, nil); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	body := actionBody{Kind: actTopicReplay, Topic: "t", Target: "u", Only: []int32{0}}
	id := r.startReplay(body)
	good := r.c.src
	r.c.replays = r.runner(stalling{Source: good, after: 10})

	if worked, err := r.c.replays.Step(r.ctx); !worked || err != nil {
		t.Fatalf("the lot that read something: %v %v", worked, err)
	}
	// A silence is first waited for (a leader that changed): no failure, the job goes on.
	for i := range 3 {
		if worked, err := r.c.replays.Step(r.ctx); worked || err != nil {
			t.Fatalf("the wait %d: %v %v", i, worked, err)
		}
	}
	if job := r.replayJob(id); job.State != store.ReplayRunning || job.DoneMessages != 10 {
		t.Fatalf("job while waiting: %+v", job)
	}
	// Once the wait (5 minutes, lsoWait of the replay package) is over, the lots fail.
	r.clk.Advance(5 * time.Minute)
	for i := range 3 {
		worked, err := r.c.replays.Step(r.ctx)
		if worked || err == nil || !strings.Contains(err.Error(), "silen") {
			t.Fatalf("step %d: %v %v", i, worked, err)
		}
	}
	job := r.replayJob(id)
	if job.State != store.ReplayPaused || !strings.HasPrefix(job.Reason, replay.ReasonError) || !strings.Contains(job.Reason, "silen") || job.DoneMessages != 10 {
		t.Fatalf("job: %+v", job)
	}
	if got := len(r.values("u", 0)); got != 10 {
		t.Errorf("target: %d messages", got)
	}

	// The partition answers again: the rest goes through, once.
	r.c.replays = r.runner(good)
	if err := r.c.replays.Resume(r.ctx, "admin", id); err != nil {
		t.Fatal(err)
	}
	if job := r.drain(id); job.State != store.ReplayDone || job.DoneMessages != 30 {
		t.Fatalf("job: %+v", job)
	}
	if got := r.values("u", 0); len(got) != 30 {
		t.Errorf("target: %d messages", len(got))
	}
}

// The retention takes the start of the log while a replay waits: the position that is below
// it is not read from where Kafka would silently restart. The job says how many offsets it
// lost, on the screen and in the audit, and goes on from the start of the log.
func TestARetentionDuringAPauseIsToldAndNotHidden(t *testing.T) {
	r, fc := replayRig(t, "")
	fill(t, fc, "t", 3, 20)
	if err := r.c.src.TopicCreate(r.ctx, "u", 3, 1, nil); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	id := r.startReplay(actionBody{Kind: actTopicReplay, Topic: "t", Target: "u"})
	if worked, err := r.c.replays.Step(r.ctx); !worked || err != nil { // the partition 0
		t.Fatal(worked, err)
	}
	if err := r.c.replays.Pause(r.ctx, "admin", id); err != nil {
		t.Fatal(err)
	}
	// The retention takes the first 12 messages of the partition 1, and everything of the partition 2.
	if err := r.c.src.RecordsDelete(r.ctx, "t", map[int32]int64{1: 12, 2: 20}); err != nil {
		t.Fatal(err)
	}
	if err := r.c.replays.Resume(r.ctx, "admin", id); err != nil {
		t.Fatal(err)
	}
	job := r.drain(id)
	if job.State != store.ReplayDone || job.DoneMessages != 28 {
		t.Fatalf("job: %+v", job)
	}
	if n := len(r.values("u", 1)); n != 8 {
		t.Errorf("partition 1 of the target: %d", n)
	}
	raw, _ := json.Marshal(job)
	if !strings.Contains(string(raw), `"lost":32`) {
		t.Errorf("the job does not say what the retention took: %s", raw)
	}
	var done store.AuditEntry
	for _, a := range r.audits() {
		if a.Action == "replay.done" {
			done = a
		}
	}
	if !strings.Contains(string(done.Details), `"lost":32`) {
		t.Errorf("the audit of the end: %s", done.Details)
	}

}

// audits lists the entries of the journal, the latest first.
func (r *rig) audits() []store.AuditEntry {
	r.t.Helper()
	entries, err := r.server.Store().Audits(r.ctx, 100, 0)
	if err != nil {
		r.t.Fatal(err)
	}
	return entries
}
