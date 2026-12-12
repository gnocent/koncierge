//go:build bench

package recette

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
)

// The v11 trial of a replay across changes of leader, played by recette/pass-collect.sh on the bench of collect_bench_test.go: a
// method of colRun, called from TestCollectOnARealKafka once the broker that was paused is back (the two brokers alive).
//
// After a change of leader the last stable offset that ListOffsets gives may be behind the position of the replay, or not given at all
// (KIP-207), and the leader that the producer writes to is another one: the replay must neither end early nor skip, nor write a message
// twice. The source is written in transactions, some aborted and one left open while the replay runs, so that the replay reads the
// markers, skips the aborted messages and stops at the last stable offset, as a consumer in read_committed does.
//
// The criterion C4 (the replay holds for a last stable offset that is not given, and loses nothing) is brought about on the real Kafka
// by collect_freeze_test.go (freezeAtElection): a new leader answers OFFSET_NOT_AVAILABLE to a ListOffsets in read_committed until its
// high watermark has caught up with the start of its epoch, which it does when the previous leader fetches from it, or leaves the
// in-sync replicas. The previous leader is frozen (docker pause) as the election is made, with the job paused by an operator meanwhile.
// The trial fails if the job is never seen to hold.

const (
	colReplaySource = "kc-replay-src"
	colReplayTarget = "kc-replay-dst"
	colReplayParts  = 3
	// colReplayN is the number of messages (about 200 bytes each) of the source: a lot is 2,000 messages, so the replay is 60 lots
	// of a read, a write and an acknowledgment, which takes seconds, in which the leaders can be changed. The plan reads the range to count
	// it (20 s at the most, 4 partitions at once).
	colReplayN = 120_000
	// The source is written in transactions of colReplayTx messages; every tenth, from the eighth (the 8th, the 18th...), is aborted.
	// colReplayOpen more messages, on the partition 0, are written in a last transaction that stays open until the leaders have changed
	// (their keys follow the n of the others): the last stable offset of that partition stays at the first of them.
	colReplayTx = 2000
	// lotSize is the number of messages of a lot of the replay (internal/replay, lotMessages).
	lotSize       = 2000
	colReplayOpen = 30
)

// colReplayAborts says whether the transaction number tx (from 0) of the source is aborted.
func colReplayAborts(tx int) bool { return tx%10 == 7 }

// colReplayJob is what the observer of a replay saw of the job, polled while the leaders changed: the holds of the replay that told
// the last stable offset of a partition was behind the position or not available, and what is not expected of a job that waits.
type colReplayJob struct {
	mu                       sync.Mutex
	polls                    int
	wentBack, notAvailable   int // episodes: a poll that finds the reason, after one that did not
	wentBackAt, notAvailAt   string
	other, badStates         []string
	holdingBack, holdingNone bool
	staged                   bool      // the test itself has paused the job (an operator's pause, which is not a failure)
	holdFrom, holdTo         time.Time // the first and the last poll that found the reason of a hold
}

// stage tells the observer that the job is paused by the test, or not any more.
func (w *colReplayJob) stage(on bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.staged = on
}

// held is how many times the job was seen to hold, for a stable offset that went back or that was not given.
func (w *colReplayJob) held() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.wentBack + w.notAvailable
}

// heldFor is how long ago the job was first seen to hold (zero when it never was).
func (w *colReplayJob) heldFor() time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.holdFrom.IsZero() {
		return 0
	}
	return time.Since(w.holdFrom)
}

func (w *colReplayJob) saw(state, reason string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.polls++
	if state != "running" && state != "done" && !(state == "paused" && w.staged) && !slices.Contains(w.badStates, state+" ("+reason+")") {
		w.badStates = append(w.badStates, state+" ("+reason+")")
	}
	// none: the stable offset is not there yet, or the read before it went silent, or the offsets did not answer
	// in the step: three holds of replay.go (r.hold), the last two since the hold of a silent lot.
	back := strings.Contains(reason, "went back behind the position")
	none := strings.Contains(reason, "is not available yet") || strings.Contains(reason, "went silent (or gave nothing") || strings.Contains(reason, "did not answer within the step")
	if back && !w.holdingBack {
		w.wentBack++
		if w.wentBackAt == "" {
			w.wentBackAt = reason
		}
	}
	if none && !w.holdingNone {
		w.notAvailable++
		if w.notAvailAt == "" {
			w.notAvailAt = reason
		}
	}
	w.holdingBack, w.holdingNone = back, none
	if back || none {
		if w.holdFrom.IsZero() {
			w.holdFrom = time.Now()
		}
		w.holdTo = time.Now()
	}
	if reason != "" && !back && !none && len(w.other) < 3 && !slices.Contains(w.other, reason) {
		w.other = append(w.other, reason)
	}
}

// observe polls the job every 100 ms, with a client of its own (it runs beside the test, which waits for the changes of leader) until
// stop is closed; the channel it gives is closed once it has returned.
func (w *colReplayJob) observe(url string, stop <-chan struct{}) <-chan struct{} {
	end := make(chan struct{})
	go func() {
		defer close(end)
		cl := &http.Client{Timeout: 5 * time.Second}
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
			}
			resp, err := cl.Get(url)
			if err != nil {
				continue
			}
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			var out struct {
				Job ecoJob `json:"job"`
			}
			if resp.StatusCode == 200 && json.Unmarshal(body, &out) == nil {
				w.saw(out.Job.State, out.Job.Reason)
			}
		}
	}()
	return end
}

// colLeaders are the leaders of the partitions of some topics.
type colLeaders map[string][]int32

func (l colLeaders) String() string {
	var parts []string
	for _, name := range slices.Sorted(maps.Keys(l)) {
		parts = append(parts, fmt.Sprintf("%s %v", name, l[name]))
	}
	return strings.Join(parts, ", ")
}

// leadersOf reads, without any cache, the leaders of the partitions of some topics, and the replicas that each partition lists.
func (b *colBench) leadersOf(topics ...string) (colLeaders, map[string][][]int32, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	resp, err := colMetadata(ctx, b.cl, topics)
	if err != nil {
		return nil, nil, err
	}
	leaders, replicas := colLeaders{}, map[string][][]int32{}
	for _, tp := range resp.Topics {
		if tp.Topic == nil {
			continue
		}
		if err := kerr.ErrorForCode(tp.ErrorCode); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", *tp.Topic, err)
		}
		leaders[*tp.Topic] = make([]int32, len(tp.Partitions))
		replicas[*tp.Topic] = make([][]int32, len(tp.Partitions))
		for _, p := range tp.Partitions {
			leaders[*tp.Topic][p.Partition] = p.Leader
			replicas[*tp.Topic][p.Partition] = p.Replicas
		}
	}
	return leaders, replicas, nil
}

// readTopic reads a whole topic as a consumer in read_committed does, and gives its messages, from the ends and the starts of its partitions.
func (b *colBench) readTopic(topic string) ([]*kgo.Record, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	ends, err := b.adm.ListEndOffsets(ctx, topic)
	if err != nil {
		return nil, err
	}
	starts, err := b.adm.ListStartOffsets(ctx, topic)
	if err != nil {
		return nil, err
	}
	var total int64
	ends.Each(func(o kadm.ListedOffset) {
		low, _ := starts.Lookup(o.Topic, o.Partition)
		total += o.Offset - low.Offset
	})
	if err := errors.Join(ends.Error(), starts.Error()); err != nil {
		return nil, err
	}
	at := map[int32]kgo.Offset{}
	for p := range int32(colReplayParts) {
		at[p] = kgo.NewOffset().AtStart()
	}
	cl, err := kgo.NewClient(kgo.SeedBrokers(fmt.Sprintf("localhost:%d", colPorts[1].ext), fmt.Sprintf("localhost:%d", colPorts[2].ext)), kgo.ClientID("recette-collect-replay-read"),
		kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{topic: at}), kgo.FetchIsolationLevel(kgo.ReadCommitted()))
	if err != nil {
		return nil, err
	}
	defer cl.Close()
	var out []*kgo.Record
	for int64(len(out)) < total && ctx.Err() == nil {
		fetches := cl.PollFetches(ctx)
		fetches.EachRecord(func(rec *kgo.Record) { out = append(out, rec) })
	}
	if int64(len(out)) < total {
		return out, fmt.Errorf("read %d of the %d messages of %s before the delay was over", len(out), total, topic)
	}
	return out, nil
}

// replayAcrossLeaderChanges replays a topic of three partitions, whose replicas are on the two brokers, into another. While the job runs
// the node 1 becomes the leader of every partition of both topics (a change of leader), then the case of the criterion C4 is made
// (freezeAtElection: the job paused, the node 2 leading the source, messages written to it, the node 2 frozen, the node 1 elected leader
// of the source, the job resumed, the node 2 let go once the job held and went on). The source is written in transactions (some
// aborted), the last one being left open on the partition 0 until then, and committed after. Asserted: a leader really changed while the
// job was running (otherwise the trial proves nothing and fails), the job never goes to another state than running then done (but paused
// by the test), it ends done with every message of the committed transactions acknowledged, it was seen to hold for a last stable offset
// that went back or that was not given (replay.go, lot, hold: otherwise the trial fails and says what was seen), and the target holds
// exactly these messages, each key once, on the partition of the source and in its order, and none of an aborted transaction, nor of
// the one that was still open when the range was fixed (the range stops at the last stable offset), nor of those written to the source
// meanwhile. Told (fact): the duration and the moments of the changes, what the broker answered, and when the job held. The bench is
// left as the phase 2 takes it (every replica in sync, the preferred leaders, the agents of the node 2 read again).
func (r *colRun) replayAcrossLeaderChanges() {
	t, b := r.t, r.b
	t.Logf("--- phase 1c: a replay while the leaders change")
	const n = colReplayN
	b.createAssigned(colReplaySource, [][]int32{{2, 1}, {1, 2}, {2, 1}})
	b.createAssigned(colReplayTarget, [][]int32{{1, 2}, {2, 1}, {1, 2}})
	waitFor(t, "the leaders of the two topics to be the preferred ones", 60*time.Second, func() bool {
		l, rs, err := b.leadersOf(colReplaySource, colReplayTarget)
		if err != nil {
			return false
		}
		for topic, parts := range rs {
			if len(parts) != colReplayParts {
				return false
			}
			for p, rep := range parts {
				if l[topic][p] != rep[0] {
					return false
				}
			}
		}
		return true
	})

	// The source: n messages with the keys k00000000, k00000001, ..., the key k<seq> on the partition seq mod 3, written in order in
	// transactions of colReplayTx messages, some aborted. Then colReplayOpen messages (keys k<n>...) on the partition 0 in a transaction
	// that stays open: the last stable offset of that partition is the first of them, the range of the replay stops there.
	prod, err := kgo.NewClient(kgo.SeedBrokers(fmt.Sprintf("localhost:%d", colPorts[1].ext), fmt.Sprintf("localhost:%d", colPorts[2].ext)), kgo.ClientID("recette-collect-replay-write"),
		kgo.TransactionalID("kc-replay-src-tx"), kgo.TransactionTimeout(10*time.Minute),
		kgo.RecordPartitioner(kgo.ManualPartitioner()), kgo.DefaultProduceTopic(colReplaySource))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(prod.Close)
	pad := strings.Repeat("x", 180)
	record := func(seq int, partition int32) *kgo.Record {
		return &kgo.Record{Partition: partition, Key: []byte(fmt.Sprintf("k%08d", seq)), Value: []byte(fmt.Sprintf("v%08d%s", seq, pad))}
	}
	wanted := make([]bool, n+colReplayOpen) // the keys of the committed transactions
	var committed, aborted, aborts int
	began := time.Now()
	for tx, from := 0, 0; from < n; tx, from = tx+1, from+colReplayTx {
		if err := prod.BeginTransaction(); err != nil {
			t.Fatalf("begin the transaction %d of the source: %v", tx, err)
		}
		recs := make([]*kgo.Record, 0, colReplayTx)
		for seq := from; seq < min(from+colReplayTx, n); seq++ {
			recs = append(recs, record(seq, int32(seq%colReplayParts)))
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		err := prod.ProduceSync(ctx, recs...).FirstErr()
		if err == nil {
			end := kgo.TryCommit
			if colReplayAborts(tx) {
				end = kgo.TryAbort
			}
			err = prod.EndTransaction(ctx, end)
		}
		cancel()
		if err != nil {
			t.Fatalf("write the transaction %d of the source: %v", tx, err)
		}
		if colReplayAborts(tx) {
			aborted, aborts = aborted+len(recs), aborts+1
			continue
		}
		committed += len(recs)
		for seq := from; seq < from+len(recs); seq++ {
			wanted[seq] = true
		}
	}
	if err := prod.BeginTransaction(); err != nil {
		t.Fatalf("begin the last transaction of the source: %v", err)
	}
	open := make([]*kgo.Record, 0, colReplayOpen)
	for seq := n; seq < n+colReplayOpen; seq++ {
		open = append(open, record(seq, 0))
	}
	openCtx, openCancel := context.WithTimeout(context.Background(), time.Minute)
	err = prod.ProduceSync(openCtx, open...).FirstErr()
	openCancel()
	if err != nil {
		t.Fatalf("write the last transaction of the source: %v", err)
	}
	// The markers of the ended transactions are written after the commit is answered: the last stable offset is the end of each
	// partition, but on the partition 0 where it is the first message of the transaction that is open.
	waitFor(t, "the last stable offsets of the source to be where the open transaction leaves them", 30*time.Second, func() bool {
		ends, err1 := b.adm.ListEndOffsets(context.Background(), colReplaySource)
		stables, err2 := b.adm.ListCommittedOffsets(context.Background(), colReplaySource)
		if err1 != nil || err2 != nil {
			return false
		}
		for p := range int32(colReplayParts) {
			end, ok1 := ends.Lookup(colReplaySource, p)
			lso, ok2 := stables.Lookup(colReplaySource, p)
			unstable := int64(0)
			if p == 0 {
				unstable = colReplayOpen
			}
			if !ok1 || !ok2 || end.Offset-lso.Offset != unstable {
				return false
			}
		}
		return true
	})
	t.Logf("fact: %d messages written to %s (replicas [2 1] [1 2] [2 1]) in %v: %d committed, %d aborted (%d transactions of %d), and %d in a last transaction left open on the partition 0, whose first message is the last stable offset there",
		n, colReplaySource, time.Since(began).Round(100*time.Millisecond), committed, aborted, aborts, colReplayTx, colReplayOpen)

	// A Koncierge of its own on the bench, open to actions (the one of the phases does not read the messages, and is closed to changes).
	// Its cluster is called eco, which is what the helpers of the ecosystem trials (startReplay, job, endOf) address.
	top := "auth:\n  mode: none\n"
	clusters := fmt.Sprintf("  - id: eco\n    name: eco\n    bootstrap: [localhost:%d, localhost:%d]\n    collect: {topology_interval: 2s, offsets_interval: 2s, config_interval: 2s}\n    actions: {enabled: true, guardrails: {max_replay_messages: 200000}}\n",
		colPorts[1].ext, colPorts[2].ext)
	srv := start(t, top, clusters)
	c := srv.client()
	c.http.Timeout = 2 * time.Minute
	run := &ecoRun{t: t, s: srv, c: c}
	run.waitTopics(colReplaySource, colReplayTarget)

	began = time.Now()
	id, view := run.startReplay(action{"kind": "topic.replay", "topic": colReplaySource, "target": colReplayTarget})
	if view.Messages != int64(committed) || len(view.Partitions) != colReplayParts || !view.Keep {
		t.Errorf("the preview of the replay: %+v", view)
	}
	// What the job says of its last stable offset is watched from the start, beside the changes of leader.
	var watch colReplayJob
	stopWatch := make(chan struct{})
	watched := watch.observe("http://"+srv.addr+run.path(fmt.Sprintf("/replays/%d", id)), stopWatch)
	waitFor(t, "the replay to acknowledge a first lot", 2*time.Minute, func() bool {
		j := run.job(id)
		return j.State != "running" || j.DoneMessages > 0
	})

	// A change of leader while the job runs: the node 1 becomes the leader of every partition of both topics (the order of their replicas
	// is changed, then the preferred leaders are elected). The job goes on for some lots, which have its client learn the new leaders:
	// they are what it has in its cache when it is paused, for the case that follows.
	var changed struct {
		at, took time.Duration
		done     int64
		src, dst colLeaders
	}
	{
		pin, err := b.pin()
		if err != nil {
			t.Fatalf("a client of the node 1: %v", err)
		}
		beforeL, _, err := pin.leaders(colReplaySource, colReplayTarget)
		if err != nil {
			t.Fatalf("read the leaders: %v", err)
		}
		j := run.job(id)
		changed.at, changed.done = time.Since(began), j.DoneMessages
		if err := pin.lead(1, colReplaySource, colReplayTarget); err != nil {
			t.Fatalf("change the leaders: %v", err)
		}
		afterL, _, err := pin.leaders(colReplaySource, colReplayTarget)
		pin.close()
		if err != nil {
			t.Fatalf("read the leaders: %v", err)
		}
		changed.took = time.Since(began) - changed.at
		changed.src, changed.dst = colLeaders{colReplaySource: beforeL[colReplaySource]}, colLeaders{colReplaySource: afterL[colReplaySource]}
		for topic, ls := range beforeL {
			if !slices.ContainsFunc(ls, func(l int32) bool { return l != 1 }) || slices.ContainsFunc(afterL[topic], func(l int32) bool { return l != 1 }) {
				t.Errorf("the leaders of %s were %v and are %v: the node 1 should have taken the ones that it did not have", topic, ls, afterL[topic])
			}
		}
		waitFor(t, "the replay to go on with the new leaders", 30*time.Second, func() bool {
			after := run.job(id)
			return after.State != "running" || after.DoneMessages >= j.DoneMessages+4*lotSize
		})
		if after := run.job(id); after.State != "running" {
			t.Fatalf("the replay was %s (%q) %v after its start, before the case of the criterion C4 could be made: the trial proves nothing, the source has to be larger", after.State, after.Reason, time.Since(began).Round(100*time.Millisecond))
		}
	}

	// Then the case of the criterion C4 (freezeAtElection): the node 2 frozen as the node 1 becomes the leader of the source, whose last
	// stable offset the node 1 then does not give. Messages are written to the source, outside the range of the job, for that.
	plain, err := kgo.NewClient(kgo.SeedBrokers(fmt.Sprintf("localhost:%d", colPorts[1].ext), fmt.Sprintf("localhost:%d", colPorts[2].ext)), kgo.ClientID("recette-collect-replay-last"),
		kgo.RecordPartitioner(kgo.ManualPartitioner()), kgo.DefaultProduceTopic(colReplaySource))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(plain.Close)
	var seq = n + colReplayOpen
	frozen := r.freezeAtElection(run, id, &watch, func(stop <-chan struct{}) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		for {
			select {
			case <-stop:
				plain.Close()
				return
			default:
			}
			for p := range int32(colReplayParts) {
				plain.Produce(ctx, record(seq, p), nil)
				seq++
			}
			time.Sleep(2 * time.Millisecond)
		}
	})

	// The transaction left open ends on the new leader of the partition 0; the range of the job was fixed before, and stops short of it.
	commitCtx, commitCancel := context.WithTimeout(context.Background(), time.Minute)
	err = prod.EndTransaction(commitCtx, kgo.TryCommit)
	commitCancel()
	if err != nil {
		t.Fatalf("commit the transaction left open: %v", err)
	}
	waitFor(t, "the last stable offsets of the source to reach its ends once the open transaction is committed", 30*time.Second, func() bool {
		ends, err1 := b.adm.ListEndOffsets(context.Background(), colReplaySource)
		stables, err2 := b.adm.ListCommittedOffsets(context.Background(), colReplaySource)
		if err1 != nil || err2 != nil {
			return false
		}
		for p := range int32(colReplayParts) {
			end, ok1 := ends.Lookup(colReplaySource, p)
			lso, ok2 := stables.Lookup(colReplaySource, p)
			if !ok1 || !ok2 || end.Offset != lso.Offset {
				return false
			}
		}
		return true
	})

	job := run.endOf(id)
	took := time.Since(began).Round(100 * time.Millisecond)
	close(stopWatch)
	<-watched
	if job.State != "done" || job.Messages != int64(committed) || job.DoneMessages != int64(committed) || job.PartitionsDone != colReplayParts || job.DoneBytes != job.Bytes {
		t.Errorf("the replay across the changes of leader ended as %+v (reason %q), wanted done with the %d messages of the committed transactions", job, job.Reason, committed)
	}
	watch.mu.Lock()
	if len(watch.badStates) > 0 {
		t.Errorf("the job went to a state other than running and done while the leaders changed: %v", watch.badStates)
	}
	if watch.wentBack+watch.notAvailable == 0 {
		t.Errorf("the replay never held for the last stable offset of the source (%d polls of the job every 100 ms), so the hold of replay.go (lot, hold) was not exercised on this Kafka: the node 2 was frozen %v after the last write and the node 1 elected leader of the source %v after the freeze, which asked directly answered %s; the reasons the job showed: %q",
			watch.polls, frozen.frozen.Round(100*time.Millisecond), frozen.written.Round(10*time.Millisecond), frozen.listed, watch.other)
	} else {
		t.Logf("fact: the replay held for a last stable offset that went back behind its position %d times (%q) and for one not available yet %d times (%q), seen in %d polls of the job every 100 ms (at least these: a shorter hold falls between two polls), from %v to %v after the node 2 was frozen; the job did not pause or fail, and ended done",
			watch.wentBack, watch.wentBackAt, watch.notAvailable, watch.notAvailAt, watch.polls, watch.holdFrom.Sub(frozen.at).Round(100*time.Millisecond), watch.holdTo.Sub(frozen.at).Round(100*time.Millisecond))
	}
	t.Logf("fact: the new leader does not give its last stable offset: the node 2 frozen (docker pause) while messages were written to the source, the node 1 elected leader of its 3 partitions %v later, ListOffsets in read_committed asked to the node 1 answered {%s}; the job went on while the node 2 was still frozen: %v (the node 2 was frozen for %v, under the 60 s of its fencing and the 5 min of lsoWait)",
		frozen.written.Round(10*time.Millisecond), frozen.listed, frozen.released, frozen.frozen.Round(100*time.Millisecond))
	if len(watch.other) > 0 {
		t.Logf("fact: other reasons the job showed while it ran (retried failures, not counted as a fault unless the job paused): %q", watch.other)
	}
	watch.mu.Unlock()
	t.Logf("fact: the replay of %d committed messages (%d in the source), started with the replicas [2 1] [1 2] [2 1] -> [1 2] [2 1] [1 2], ends %s after %v; the node 1 became the leader of every partition of both topics at +%v with %d messages acknowledged (%v), the leaders of the source %s -> %s; then the case of the criterion C4 (below)",
		committed, n, job.State, took, changed.at.Round(100*time.Millisecond), changed.done, changed.took.Round(100*time.Millisecond), changed.src, changed.dst)

	// The target holds the messages of the committed transactions of the source, once; none of the aborted ones, nor of the one that was
	// open when the range of the job was fixed (the keys from k<n>: committed since, but beyond that range).
	recs, err := b.readTopic(colReplayTarget)
	if err != nil {
		t.Errorf("read the target: %v", err)
	}
	seen := make([]int, n)
	last := map[int32]int{}
	var twice, missing, strange, disorder, fromAborted, fromOpen []string
	for _, rec := range recs {
		var seq int
		if _, err := fmt.Sscanf(string(rec.Key), "k%d", &seq); err != nil || seq < 0 || seq >= n+colReplayOpen || !strings.HasPrefix(string(rec.Value), fmt.Sprintf("v%08d", seq)) || (seq < n && rec.Partition != int32(seq%colReplayParts)) {
			if len(strange) < 5 {
				strange = append(strange, fmt.Sprintf("%s/%d@%d key %q", rec.Topic, rec.Partition, rec.Offset, rec.Key))
			}
			continue
		}
		if seq >= n {
			if len(fromOpen) < 5 {
				fromOpen = append(fromOpen, fmt.Sprintf("k%08d", seq))
			}
			continue
		}
		if !wanted[seq] {
			if len(fromAborted) < 5 {
				fromAborted = append(fromAborted, fmt.Sprintf("k%08d", seq))
			}
			continue
		}
		if prev, ok := last[rec.Partition]; ok && seq < prev && len(disorder) < 5 {
			disorder = append(disorder, fmt.Sprintf("k%08d after k%08d on the partition %d", seq, prev, rec.Partition))
		}
		last[rec.Partition] = seq
		if seen[seq]++; seen[seq] == 2 && len(twice) < 5 {
			twice = append(twice, fmt.Sprintf("k%08d", seq))
		}
	}
	absent := 0
	for seq, k := range seen {
		if k == 0 && wanted[seq] {
			if absent++; len(missing) < 5 {
				missing = append(missing, fmt.Sprintf("k%08d", seq))
			}
		}
	}
	if len(recs) != committed || len(twice) > 0 || absent > 0 || len(strange) > 0 || len(disorder) > 0 || len(fromAborted) > 0 || len(fromOpen) > 0 {
		t.Errorf("the target holds %d messages for the %d committed of the source: %d keys missing (%v), seen twice (%v), strange (%v), out of order (%v), of an aborted transaction (%v), of the transaction that was open (%v)",
			len(recs), committed, absent, missing, twice, strange, disorder, fromAborted, fromOpen)
	}
	t.Logf("fact: the target %s holds %d messages, the %d of the committed transactions of %s, each key once (none twice, none missing), on the partition of the source and in its order, as a consumer in read_committed reads them; none of the %d of the %d aborted transactions, nor of the %d of the transaction that was open when the range was fixed",
		colReplayTarget, len(recs), committed, colReplaySource, aborted, aborts, colReplayOpen)

	// Nothing is left on the bench for the phases that follow.
	srv.cmd.Process.Kill()
	srv.cmd.Wait()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := b.adm.DeleteTopics(ctx, colReplaySource, colReplayTarget); err != nil {
		t.Logf("delete the topics of the trial: %v", err)
	}

	// The bench as the phase 2 expects it, as the trial 1b leaves it: the node 2 was frozen for some seconds (it is unfrozen), so the
	// replicas are put in sync again, the preferred leaders elected, and the agents of the node 2 read again.
	tBack := frozen.at.Add(frozen.frozen)
	waitFor(t, "every partition to be in sync again", 240*time.Second, func() bool {
		ok, _ := b.settled(false)
		return ok
	})
	{
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		_, err := b.adm.ElectLeaders(ctx, kadm.ElectPreferredReplica, nil)
		cancel()
		if err != nil {
			t.Logf("the preferred leaders asked back after the freeze: %v", err)
		}
	}
	waitFor(t, "the preferred leaders to be elected", 120*time.Second, func() bool {
		ok, _ := b.settled(true)
		return ok
	})
	for _, c := range []string{"prom", "jol"} {
		waitFor(t, "the agent of the broker 2 to be read again in "+c, 240*time.Second, func() bool {
			for _, it := range r.agents(c).Brokers.Items {
				if it.Name == "2" && it.OK && it.OKAt > tBack.UnixMilli() {
					return true
				}
			}
			return false
		})
	}
}
