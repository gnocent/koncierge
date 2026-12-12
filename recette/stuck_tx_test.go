//go:build bench

package recette

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// Item T4.7 of the v21 (the proof of the last stable offset of the v20) on a real Kafka, on the bench
// banc-consoles/offsets (recette/pass-stuck.sh tx plays 3.9.2 and 4.4.0). A producer with a transactional id
// leaves a transaction open for longer than the window of the verdict (5 minutes), on a partition that holds
// committed transactions before it and another committed transaction after it; the last stable offset (the end
// that a consumer of read_committed reaches) is the first offset of the open transaction, which Kafka itself
// tells (kafka-transactions describe-producers: CurrentTransactionStartOffset).
//
//   - the consumers are there before the data and advance with it (four committed transactions, read one after the
//     other: Koncierge says nothing of a group before it saw two advances of it);
//   - a consumer of read_committed (the Java client, kafka-console-consumer) that reads all it can and commits where it
//     stands (the last stable offset) is not told stuck, on the stream of __consumer_offsets (main) nor on the captures
//     alone (caps), however long the transaction stays open, and its verdict is not "unknown";
//   - the witness, a consumer of franz-go that goes on polling and commits again, every 5 s, the position it had before
//     the last committed transaction (messages it could read and does not), is group_stuck with the verdict stuck on both, once
//     the window has passed;
//   - the transaction ended, the first one reads what the open transaction held and is up to date.
//
// The oracles are Kafka's tools run in the container (kafka-transactions, kafka-consumer-groups,
// kafka-get-offsets), not Koncierge. The facts that the run finds out are logged as "fact: ..." lines.

const (
	stxTopic   = "stx-t"
	stxParts   = 3
	stxOK      = "stx-ok-g"
	stxWitness = "stx-wit-g"
	stxFranz   = "stx-fg-g"
	// stxTxTimeout is transaction.timeout.ms of the producers: past the window, under the 15 minutes that a broker allows.
	stxTxTimeout = 12 * time.Minute
	// stxHold is how long after the last advance of the first group the test goes on looking at it: the window of
	// the verdict, and what it takes the captures and the reading of the last stable offset to be sure.
	stxHold = stkWindow + 90*time.Second
)

// stxMember is a consumer of read_committed in a group (the classic protocol) that commits the position that the
// client holds, and, from the moment the test pins a partition (pin), commits again the offset that the partition was
// committed at every 5 s: a consumer that goes on polling and stands still before the end of what it can read.
type stxMember struct {
	cl     *kgo.Client
	cancel context.CancelFunc
	done   chan struct{}
	once   sync.Once

	commits atomic.Int64
	failure atomic.Value // the last error of a commit, a string
	mu      sync.Mutex
	pinned  map[int32]int64 // the partitions that are committed again at the same offset
	last    map[int32]int64 // what it committed last, by partition
	moved   time.Time       // when a commit moved a position forward for the last time
}

// javaConsumer starts kafka-console-consumer in the container of the first broker: a consumer of the Java client, of
// read_committed, in the group, that commits its position by itself every 5 s. The bench removes it with the containers.
func (b *offsBench) javaConsumer(group string) {
	b.t.Helper()
	cmd := exec.Command("docker", "exec", "-e", "KAFKA_HEAP_OPTS=-Xms32m -Xmx128m", "kc-offsets-n1", "/opt/kafka/bin/kafka-console-consumer.sh",
		"--bootstrap-server", "kc-offsets-n1:9092", "--topic", stxTopic, "--group", group, "--from-beginning", "--isolation-level", "read_committed",
		"--consumer-property", "auto.commit.interval.ms=5000")
	if err := cmd.Start(); err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
	})
}

func (b *offsBench) stxMemberStart(group string) *stxMember {
	b.t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(offsPlain...), kgo.ClientID("recette-"+group), kgo.ConsumerGroup(group), kgo.ConsumeTopics(stxTopic),
		kgo.FetchIsolationLevel(kgo.ReadCommitted()), kgo.Balancers(kgo.RangeBalancer()), kgo.DisableAutoCommit(),
		kgo.HeartbeatInterval(time.Second), kgo.FetchMaxWait(500*time.Millisecond))
	if err != nil {
		b.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	m := &stxMember{cl: cl, cancel: cancel, done: make(chan struct{}), last: map[int32]int64{}}
	b.t.Cleanup(m.stop)
	go func() {
		defer close(m.done)
		lastAt := time.Now()
		for ctx.Err() == nil {
			pctx, pc := context.WithTimeout(ctx, time.Second)
			cl.PollFetches(pctx)
			pc()
			if time.Since(lastAt) < 5*time.Second {
				continue
			}
			offs := cl.UncommittedOffsets()[stxTopic]
			m.mu.Lock()
			for p, at := range m.pinned {
				if offs == nil {
					offs = map[int32]kgo.EpochOffset{}
				}
				offs[p] = kgo.EpochOffset{Epoch: -1, Offset: at}
			}
			m.mu.Unlock()
			if len(offs) == 0 {
				continue
			}
			cctx, cc := context.WithTimeout(ctx, 10*time.Second)
			var failed error
			cl.CommitOffsetsSync(cctx, map[string]map[int32]kgo.EpochOffset{stxTopic: offs}, func(_ *kgo.Client, _ *kmsg.OffsetCommitRequest, resp *kmsg.OffsetCommitResponse, err error) {
				failed = err
				if resp == nil {
					return
				}
				for _, t := range resp.Topics {
					for _, p := range t.Partitions {
						if e := kerr.ErrorForCode(p.ErrorCode); e != nil && failed == nil {
							failed = e
						}
					}
				}
			})
			cc()
			if failed != nil {
				m.failure.Store(failed.Error())
				continue
			}
			lastAt = time.Now()
			m.commits.Add(1)
			m.mu.Lock()
			for p, eo := range offs {
				if eo.Offset > m.last[p] {
					m.moved = time.Now()
				}
				m.last[p] = eo.Offset
			}
			m.mu.Unlock()
		}
	}()
	return m
}

// pin makes the member commit the partition again, at the offset it was committed at, whatever it reads from now on.
func (m *stxMember) pin(partition int32) int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pinned == nil {
		m.pinned = map[int32]int64{}
	}
	m.pinned[partition] = m.last[partition]
	return m.last[partition]
}

func (m *stxMember) stop() {
	m.once.Do(func() {
		m.cancel()
		<-m.done
		m.cl.Close()
	})
}

// lastMoved is when a commit last moved a position forward.
func (m *stxMember) lastMoved() time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.moved
}

func (m *stxMember) committed() map[int32]int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[int32]int64{}
	for p, at := range m.last {
		out[p] = at
	}
	return out
}

// stxPosition is a line of kafka-consumer-groups --describe: where the group stands on a partition, and the end
// that the tool reads (the high watermark, which an open transaction does not hold back).
type stxPosition struct {
	Current, End, Lag int64
	Committed         bool
}

// groupPositions is what kafka-consumer-groups --describe says of a group, by topic and partition.
func (b *offsBench) groupPositions(group string) map[string]map[int32]stxPosition {
	b.t.Helper()
	out := b.tool("kafka-consumer-groups.sh", "--describe", "--group", group)
	res := map[string]map[int32]stxPosition{}
	col := map[string]int{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if f[0] == "GROUP" {
			for i, name := range f {
				col[name] = i
			}
			continue
		}
		if f[0] != group || len(col) == 0 || len(f) <= col["LAG"] {
			continue
		}
		part, err := strconv.ParseInt(f[col["PARTITION"]], 10, 32)
		if err != nil {
			continue
		}
		cur, errCur := strconv.ParseInt(f[col["CURRENT-OFFSET"]], 10, 64)
		end, _ := strconv.ParseInt(f[col["LOG-END-OFFSET"]], 10, 64)
		lag, _ := strconv.ParseInt(f[col["LAG"]], 10, 64)
		topic := f[col["TOPIC"]]
		if res[topic] == nil {
			res[topic] = map[int32]stxPosition{}
		}
		res[topic][int32(part)] = stxPosition{Current: cur, End: end, Lag: lag, Committed: errCur == nil}
	}
	return res
}

// openTransactionStart is the first offset of the transaction that is open on a partition, by
// kafka-transactions describe-producers (-1 when none is).
func (b *offsBench) openTransactionStart(topic string, partition int32) int64 {
	b.t.Helper()
	out := b.tool("kafka-transactions.sh", "describe-producers", "--topic", topic, "--partition", strconv.Itoa(int(partition)))
	start := int64(-1)
	var col = -1
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if f[0] == "ProducerId" {
			for i, name := range f {
				if name == "CurrentTransactionStartOffset" {
					col = i
				}
			}
			continue
		}
		if col < 0 || len(f) <= col {
			continue
		}
		if at, err := strconv.ParseInt(f[col], 10, 64); err == nil && at >= 0 && (start < 0 || at < start) {
			start = at
		}
	}
	return start
}

// highWatermarks is what kafka-get-offsets says of the end of each partition of a topic (read_uncommitted).
func (b *offsBench) highWatermarks(topic string) map[int32]int64 {
	b.t.Helper()
	out := b.tool("kafka-get-offsets.sh", "--topic", topic, "--time", "-1")
	res := map[int32]int64{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimSpace(line), ":")
		if len(f) != 3 || f[0] != topic {
			continue
		}
		p, err1 := strconv.ParseInt(f[1], 10, 32)
		at, err2 := strconv.ParseInt(f[2], 10, 64)
		if err1 == nil && err2 == nil {
			res[int32(p)] = at
		}
	}
	return res
}

// stxProducer is a producer with a transactional id, that writes where it is told (the partition is a field
// of the record), on the topic of the test.
func (b *offsBench) stxProducer(id string) *kgo.Client {
	b.t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(offsPlain...), kgo.ClientID("recette-"+id), kgo.TransactionalID(id),
		kgo.TransactionTimeout(stxTxTimeout), kgo.RecordPartitioner(kgo.ManualPartitioner()), kgo.DefaultProduceTopic(stxTopic))
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(cl.Close)
	return cl
}

// transaction writes the records, and ends the transaction by commit; with leaveOpen, it stops before the end.
func stxTransaction(t *testing.T, cl *kgo.Client, leaveOpen bool, recs ...*kgo.Record) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := cl.BeginTransaction(); err != nil {
		t.Fatalf("begin a transaction: %v", err)
	}
	if err := cl.ProduceSync(ctx, recs...).FirstErr(); err != nil {
		t.Fatalf("write a transaction: %v", err)
	}
	if leaveOpen {
		return
	}
	if err := cl.EndTransaction(ctx, kgo.TryCommit); err != nil {
		t.Fatalf("commit a transaction: %v", err)
	}
}

func stxRecords(prefix string, partition int32, n int) []*kgo.Record {
	recs := make([]*kgo.Record, n)
	for i := range recs {
		recs[i] = &kgo.Record{Partition: partition, Value: []byte(fmt.Sprintf("%s-%d", prefix, i))}
	}
	return recs
}

func TestStuckBehindAnOpenTransactionOnARealKafka(t *testing.T) {
	b := offsUp(t)
	b.topic(stxTopic, stxParts)
	// The internal topic is made by the first commit, and the stream of main reads it from there.
	if err := b.commitAdmin("stx-boot", stxTopic, stxParts, 0); err != nil {
		t.Fatal(err)
	}
	s := offsKoncierge(t, offsCluster("main", offsPlain, offsFast, ""), offsCluster("caps", offsPlain, offsFastNoStream, ""))
	c := s.client()
	for _, id := range stkClusters {
		waitFor(t, "the first reading of "+id, 90*time.Second, func() bool {
			var sum struct{ Counts struct{ Brokers int } }
			return c.get("/api/v1/clusters/"+id+"/summary", &sum) == 200
		})
	}
	offsLive(t, c, "main")
	w := stkWatch(t, s)
	began := time.Now()

	// The consumers are there before the data, as they are in life, and they advance with it: Koncierge says nothing of a
	// group before it saw two advances of it. The first is a consumer of Kafka itself (kafka-console-consumer, the Java
	// client: read_committed, the commit of its position every 5 s), the one that a Flink job or an application of the
	// Java client is. The witness is a client of franz-go that reads like it until the test pins its position. The
	// third reads like the first, with franz-go.
	b.javaConsumer(stxOK)
	wit := b.stxMemberStart(stxWitness)
	fg := b.stxMemberStart(stxFranz)

	// Committed transactions: on the three partitions, then two on the partition 0, each read by the consumers before the
	// next one. The end marker of the last is the offset just before the transaction that stays open.
	done := b.stxProducer("kc-stx-done")
	reads := func(what string) {
		t.Helper()
		waitDump(t, "the consumers to have read "+what, 3*time.Minute, func() bool {
			ends := b.highWatermarks(stxTopic)
			pos := b.groupPositions(stxOK)[stxTopic]
			for p := int32(0); p < stxParts; p++ {
				if pos[p].Current != ends[p] {
					return false
				}
			}
			return wit.committed()[0] >= ends[0]-1 && fg.committed()[0] >= ends[0]-1
		}, func() {
			t.Logf("dump: ends %v; %s %+v; %s committed %v (error %v); %s committed %v (error %v)", b.highWatermarks(stxTopic), stxOK, b.groupPositions(stxOK),
				stxWitness, wit.committed(), wit.failure.Load(), stxFranz, fg.committed(), fg.failure.Load())
		})
	}
	var first []*kgo.Record
	for p := int32(0); p < stxParts; p++ {
		first = append(first, stxRecords(fmt.Sprintf("first-%d", p), p, 10)...)
	}
	stxTransaction(t, done, false, first...)
	reads("the first transaction")
	// Koncierge counts a first commit as a position, not as an advance: it takes three transactions read one after the
	// other for it to have seen two advances.
	stxTransaction(t, done, false, stxRecords("second", 0, 6)...)
	reads("the second transaction")
	stxTransaction(t, done, false, stxRecords("second-bis", 0, 6)...)
	reads("the third transaction")
	// From here the witness commits the same offset again: it stands still, polling, a few messages short of the end
	// of what it could read.
	pinned := wit.pin(0)
	stxTransaction(t, done, false, stxRecords("third", 0, 6)...)
	waitDump(t, stxOK+" to have read the last committed transaction", 3*time.Minute, func() bool {
		return b.groupPositions(stxOK)[stxTopic][0].Current == b.highWatermarks(stxTopic)[0]
	}, func() { t.Logf("dump: %s: %+v", stxOK, b.groupPositions(stxOK)) })

	// The transaction that stays open, on the partition 0: a producer that writes and never ends (what Flink does between
	// two checkpoints). A committed transaction of another producer follows it: it is beyond the last stable offset too.
	open := b.stxProducer("kc-stx-open")
	stxTransaction(t, open, true, stxRecords("open", 0, 10)...)
	openedAt := time.Now()
	stxTransaction(t, done, false, stxRecords("after", 0, 5)...)

	lso := b.openTransactionStart(stxTopic, 0)
	ends := b.highWatermarks(stxTopic)
	t.Logf("fact: Kafka says (kafka-transactions describe-producers) that the transaction open on %s/0 began at offset %d; the ends (kafka-get-offsets) are %v", stxTopic, lso, ends)
	t.Logf("fact: the oracle of the open transaction is kafka-transactions.sh describe-producers (CurrentTransactionStartOffset), run in the container; the producer that leaves it open has transaction.timeout.ms = %s (the broker's transaction.max.timeout.ms is 15 minutes by default), the window of the verdict is %s", stxTxTimeout, stkWindow)
	if lso-pinned < 2 || ends[0] < lso+10+5 {
		t.Fatalf("the transaction left open began at %d, the end of the partition 0 is %d, the witness stands at %d: want an open transaction of 10 records and a committed one after it, and a witness at least 2 offsets short of the last stable offset", lso, ends[0], pinned)
	}

	// What Kafka holds for each of them: the first stands at the last stable offset of the partition 0, and at the
	// end of the other two; the witness stands a few messages below it.
	pos := b.groupPositions(stxOK)[stxTopic]
	t.Logf("fact: %s, the Java consumer, by kafka-consumer-groups: %+v", stxOK, pos)
	if !pos[0].Committed || pos[0].Current != lso {
		t.Fatalf("%s stands at %d on %s/0 (kafka-consumer-groups: %+v), the last stable offset is %d: the consumer of read_committed does not stop where the test says it does", stxOK, pos[0].Current, stxTopic, pos[0], lso)
	}
	for p := int32(1); p < stxParts; p++ {
		if pos[p].Current != ends[p] {
			t.Errorf("%s stands at %d on %s/%d, the end is %d", stxOK, pos[p].Current, stxTopic, p, ends[p])
		}
	}
	if lag := pos[0].End - pos[0].Current; lag != ends[0]-lso {
		t.Errorf("%s: the lag by the end of the partition is %d, want %d (what the open transaction and the one after it hold)", stxOK, lag, ends[0]-lso)
	}
	if wp := b.groupPositions(stxWitness)[stxTopic]; wp[0].Current != pinned {
		t.Fatalf("%s stands at %d on %s/0 (%+v), want %d: %d offsets below the last stable offset", stxWitness, wp[0].Current, stxTopic, wp[0], pinned, lso-pinned)
	}
	fp := b.groupPositions(stxFranz)[stxTopic]
	if !fp[0].Committed || fp[0].Current != lso-1 {
		t.Fatalf("%s stands at %d on %s/0 (kafka-consumer-groups: %+v), want %d, one below the last stable offset %d: the test does not hold the case of the client that commits the offset after its last message", stxFranz, fp[0].Current, stxTopic, fp[0], lso-1, lso)
	}
	t.Logf("fact: %s, a consumer of franz-go that commits what it holds (the offset after the last record it read), stands at %d on %s/0, the last stable offset being %d (the marker that closes the transaction before the open one is at %d); it committed %v",
		stxFranz, fp[0].Current, stxTopic, lso, lso-1, fg.committed())
	t.Logf("fact: %s, the witness, stands at %d on %s/0: %d offsets below the last stable offset, which hold the last committed transaction (6 messages and its marker) that it never committed", stxWitness, pinned, stxTopic, lso-pinned)
	isStuck := func(o stkObs) bool {
		return o.has("group_stuck") || o.has("stopped_with_lag") || o.verdict == "stuck" || o.verdict == "stopped"
	}

	// The witness is told stuck, on both clusters, once the window has passed.
	wmoved := wit.lastMoved() // the window runs from its last advance, as the other stuck assertions have it (stuck_test.go)
	for _, cluster := range stkClusters {
		waitDump(t, stxWitness+" to be group_stuck on "+cluster, stkWindow+4*time.Minute, func() bool {
			_, found := w.first(cluster, stxWitness, began, func(o stkObs) bool { return o.has("group_stuck") })
			return found
		}, offsDump(c, cluster, stxWitness))
		o, _ := w.first(cluster, stxWitness, began, func(o stkObs) bool { return o.has("group_stuck") })
		t.Logf("fact: %s (%d offsets below the last stable offset) group_stuck on %s %s after the transaction was left open (window %s): %s", stxWitness, lso-pinned, cluster, o.at.Sub(openedAt).Round(time.Second), stkWindow, o)
		if o.at.Before(wmoved.Add(stkWindow - 6*time.Second)) {
			t.Errorf("%s on %s: group_stuck %s after its last advance, before the window of %s was over", stxWitness, cluster, o.at.Sub(wmoved).Round(time.Second), stkWindow)
		}
		waitDump(t, stxWitness+" to have the verdict stuck on "+cluster, 30*time.Second, func() bool {
			l, found := w.latest(cluster, stxWitness)
			return found && l.verdict == "stuck"
		}, offsDump(c, cluster, stxWitness))
		page := stkGroup(c, cluster, stxWitness)
		t.Logf("fact: page of %s on %s while stuck: %s", stxWitness, cluster, page)
	}

	// The first one is told nothing, up to well after the window, with the transaction still open.
	time.Sleep(max(time.Until(openedAt.Add(stxHold)), 0))
	for _, cluster := range stkClusters {
		if o, bad := w.ever(cluster, stxOK, began, isStuck); bad {
			t.Errorf("%s on %s is told stuck or stopped while it stands at the last stable offset behind an open transaction: %s", stxOK, cluster, o)
		}
		healthy, n := w.share(cluster, stxOK, openedAt, func(o stkObs) bool { return o.verdict == "healthy" })
		t.Logf("fact: %s on %s: healthy in %.0f %% of the %d readings since the transaction was left open; timeline: %s", stxOK, cluster, healthy*100, n, w.timeline(cluster, stxOK, began))
		page := stkGroup(c, cluster, stxOK)
		t.Logf("fact: page of %s on %s %s after the transaction was left open: %s", stxOK, cluster, time.Since(openedAt).Round(time.Second), page)
		if page.Summary.Verdict.Name == "stuck" || page.Summary.Verdict.Name == "stopped" || page.Summary.StalledTotal != 0 {
			t.Errorf("page of %s on %s: %s, want no stalled partition and a verdict that is neither stuck nor stopped", stxOK, cluster, page)
		}
		// It must not be told nothing for lack of having seen it move: it advanced several times before.
		if page.Summary.Verdict.Name == "unknown" {
			t.Errorf("page of %s on %s: the verdict is unknown, the test does not prove that the group is judged: %s", stxOK, cluster, page)
		}
		// A client that commits the offset after its last message (franz-go, librdkafka) stops one offset short of the last
		// stable offset: the marker of the transaction that ended before the open one. It has read all it can too.
		if fgo, bad := w.ever(cluster, stxFranz, began, isStuck); bad {
			t.Errorf("%s (franz-go, %d offset short of the last stable offset) on %s is told stuck or stopped: %s; timeline: %s", stxFranz, lso-fp[0].Current, cluster, fgo, w.timeline(cluster, stxFranz, began))
		}
		// Not told nothing either: it was read during the open transaction, and its verdict is a judgment, not unknown.
		if _, n := w.share(cluster, stxFranz, openedAt, func(stkObs) bool { return true }); n == 0 {
			t.Errorf("%s on %s: no reading of it since the transaction was left open, the test does not prove that it is judged", stxFranz, cluster)
		}
		fpage := stkGroup(c, cluster, stxFranz)
		t.Logf("fact: page of %s (franz-go) on %s %s after the transaction was left open: %s", stxFranz, cluster, time.Since(openedAt).Round(time.Second), fpage)
		if fpage.Summary.Verdict.Name == "unknown" || fpage.Summary.Verdict.Name == "stuck" || fpage.Summary.Verdict.Name == "stopped" || fpage.Summary.StalledTotal != 0 {
			t.Errorf("page of %s (franz-go) on %s: %s, want no stalled partition and a verdict that is neither unknown, stuck nor stopped", stxFranz, cluster, fpage)
		}
	}
	// The transaction was still open for longer than the window, by Kafka's word.
	if at := b.openTransactionStart(stxTopic, 0); at != lso {
		t.Errorf("the transaction open on %s/0 began at %d at the end of the wait, at %d at first: it was ended or aborted before the window was over", stxTopic, at, lso)
	}
	openFor := time.Since(openedAt)
	t.Logf("fact: the transaction had been open for %s (the window is %s) when Kafka last said it was", openFor.Round(time.Second), stkWindow)
	if openFor <= stkWindow {
		t.Errorf("the transaction was open for %s only, the window is %s", openFor.Round(time.Second), stkWindow)
	}

	// The transaction ended, the first one reads what it held and is up to date.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	err := open.EndTransaction(ctx, kgo.TryCommit)
	cancel()
	if err != nil {
		t.Fatalf("commit the transaction left open: %v", err)
	}
	ended := time.Now()
	waitFor(t, stxOK+" to read what the transaction held", 2*time.Minute, func() bool {
		cur := b.groupPositions(stxOK)[stxTopic]
		return len(cur) == stxParts && cur[0].Lag <= 1 && cur[1].Lag <= 1 && cur[2].Lag <= 1
	})
	t.Logf("fact: %s up to date %s after the transaction was committed: %+v", stxOK, time.Since(ended).Round(time.Second), b.groupPositions(stxOK)[stxTopic])
	// The window being long over when the transaction ends, a group that waits for its next commit to move is told stuck
	// for a moment: said, not judged (the commit comes every 5 s).
	for _, cluster := range stkClusters {
		if o, bad := w.first(cluster, stxOK, began, func(o stkObs) bool { return o.at.Before(ended) && isStuck(o) }); bad {
			t.Errorf("%s on %s is told stuck or stopped before the transaction ended: %s", stxOK, cluster, o)
		}
		if o, bad := w.first(cluster, stxOK, ended, isStuck); bad {
			t.Logf("fact: %s on %s is told stuck %s after the transaction was committed, until its next commit moved its position: %s; timeline: %s", stxOK, cluster, o.at.Sub(ended).Round(time.Second), o, w.timeline(cluster, stxOK, ended))
		}
	}
}
