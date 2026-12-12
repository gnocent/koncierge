package kafkaclient

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// txLog writes on the partition 0 of the topic a of a fake broker: plain messages, and
// transactions that are committed, aborted or left open.
type txLog struct {
	t     *testing.T
	fc    *kfake.Cluster
	plain *kgo.Client
	n     int
}

func newTxLog(t *testing.T, fc *kfake.Cluster) *txLog {
	t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return &txLog{t: t, fc: fc, plain: cl}
}

func (l *txLog) records(prefix string, n int) []*kgo.Record {
	out := make([]*kgo.Record, n)
	for i := range out {
		l.n++
		out[i] = &kgo.Record{Topic: "a", Partition: 0, Value: fmt.Appendf(nil, "%s-%d", prefix, l.n)}
	}
	return out
}

func (l *txLog) write(prefix string, n int) {
	l.t.Helper()
	if err := l.plain.ProduceSync(context.Background(), l.records(prefix, n)...).FirstErr(); err != nil {
		l.t.Fatal(err)
	}
}

// transaction writes n messages in a transaction and ends it (nil: leaves it open).
func (l *txLog) transaction(prefix string, n int, end *kgo.TransactionEndTry) {
	l.t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(l.fc.ListenAddrs()...), kgo.TransactionalID(fmt.Sprintf("tx-%s-%d", prefix, l.n)), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	if err != nil {
		l.t.Fatal(err)
	}
	l.t.Cleanup(cl.Close)
	if err := cl.BeginTransaction(); err != nil {
		l.t.Fatal(err)
	}
	if err := cl.ProduceSync(context.Background(), l.records(prefix, n)...).FirstErr(); err != nil {
		l.t.Fatal(err)
	}
	if end != nil {
		if err := cl.EndTransaction(context.Background(), *end); err != nil {
			l.t.Fatal(err)
		}
	}
}

var (
	tryCommit = kgo.TryCommit
	tryAbort  = kgo.TryAbort
)

// scanned is what a scan gave: the messages (with their offsets) and the markers.
type scanned struct {
	messages []string
	markers  []int64
	offsets  []int64
}

func (s *scanned) add(r *kgo.Record) bool {
	if r.Attrs.IsControl() {
		s.markers = append(s.markers, r.Offset)
		return true
	}
	s.messages = append(s.messages, string(r.Value))
	s.offsets = append(s.offsets, r.Offset)
	return true
}

func count(values []string, prefix string) (n int) {
	for _, v := range values {
		if strings.HasPrefix(v, prefix) {
			n++
		}
	}
	return n
}

// A log that ends on the marker of a transaction: a scan that reads it as a consumer in
// read_committed does reaches its end, at once, the marker given to say that the position
// moved over it. The plain Scan (the reading of messages on the screen) does not give
// markers and ends on a silence, as it always did.
func TestAScanCommittedReachesTheEndOfALogThatEndsOnAMarker(t *testing.T) {
	fc, cl := fake(t)
	l := newTxLog(t, fc)
	l.write("plain", 3)
	l.transaction("committed", 2, &tryCommit) // offsets 3, 4, and the marker at 5
	ctx := context.Background()

	var got scanned
	start := time.Now()
	if err := cl.ScanCommitted(ctx, "a", 0, 0, got.add); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took >= scanIdle {
		t.Errorf("the scan waited for a silence (%s)", took)
	}
	if len(got.messages) != 5 || len(got.markers) != 1 || got.markers[0] != 5 {
		t.Errorf("messages %v, markers %v", got.messages, got.markers)
	}

	var plain scanned
	err := cl.Scan(ctx, "a", 0, 0, plain.add)
	if !errors.Is(err, ErrScanIdle) || len(plain.messages) != 5 || len(plain.markers) != 0 {
		t.Errorf("Scan: %v, %d messages, %d markers", err, len(plain.messages), len(plain.markers))
	}
}

// A scan in read_committed leaves out what an aborted transaction wrote and stops before a
// transaction that is still open; the plain Scan reads both.
func TestAScanCommittedLeavesOutAbortedMessagesAndStopsBeforeAnOpenTransaction(t *testing.T) {
	fc, cl := fake(t)
	l := newTxLog(t, fc)
	l.write("plain", 3)
	l.transaction("aborted", 2, &tryAbort) // 3, 4, marker 5
	l.write("plain", 2)                    // 6, 7
	l.transaction("open", 2, nil)          // 8, 9, no marker
	ctx := context.Background()

	stable, _, err := cl.CommittedOffsets(ctx, []string{"a"})
	if err != nil {
		t.Fatal(err)
	}
	end, _, _ := cl.EndOffsets(ctx, []string{"a"})
	if s, _ := stable.Get("a", 0); s != 8 {
		t.Errorf("last stable offset %d, want 8", s)
	}
	if e, _ := end.Get("a", 0); e != 10 {
		t.Errorf("end offset %d, want 10", e)
	}

	var got scanned
	start := time.Now()
	if err := cl.ScanCommitted(ctx, "a", 0, 0, got.add); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took >= scanIdle {
		t.Errorf("the scan waited for a silence (%s)", took)
	}
	if len(got.messages) != 5 || count(got.messages, "plain") != 5 || count(got.messages, "aborted") != 0 || count(got.messages, "open") != 0 {
		t.Errorf("messages: %v", got.messages)
	}
	if got.offsets[len(got.offsets)-1] != 7 {
		t.Errorf("offsets: %v", got.offsets)
	}

	var plain scanned
	cl2, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := cl.Scan(cl2, "a", 0, 0, plain.add); err != nil && !errors.Is(err, ErrScanIdle) {
		t.Fatal(err)
	}
	if count(plain.messages, "aborted") != 2 || count(plain.messages, "open") != 2 {
		t.Errorf("Scan reads everything, as it did: %v", plain.messages)
	}
}

// A silence before the end stays a silence in read_committed: never an end.
func TestAScanCommittedOnASilenceSaysSo(t *testing.T) {
	cl := short(t)
	read := 0
	err := cl.ScanCommitted(context.Background(), "s", 0, 0, func(*kgo.Record) bool { read++; return true })
	if !errors.Is(err, ErrScanIdle) || read != 5 {
		t.Errorf("%d read: %v", read, err)
	}
}

// The first records acknowledged of a batch are told, in the order that the records were given
// in, whatever the order of the answers.
func TestTheAcknowledgedPrefixOfABatch(t *testing.T) {
	recs := make([]*kgo.Record, 5)
	for i := range recs {
		recs[i] = &kgo.Record{Value: []byte{byte(i)}}
	}
	boom := errors.New("boom")
	results := kgo.ProduceResults{
		{Record: recs[3]}, // an answer that comes before the others
		{Record: recs[0]},
		{Record: recs[2], Err: boom},
		{Record: recs[1]},
		{Record: recs[4], Err: boom},
	}
	if got := ackedPrefix(recs, results); got != 2 {
		t.Errorf("prefix %d, want 2", got)
	}
	if got := ackedPrefix(recs, kgo.ProduceResults{}); got != 0 {
		t.Errorf("no answers: %d", got)
	}
	all := kgo.ProduceResults{}
	for _, r := range recs {
		all = append(all, kgo.ProduceResult{Record: r})
	}
	if got := ackedPrefix(recs, all); got != 5 {
		t.Errorf("all: %d", got)
	}
	// The error of a batch is a PartialWrite that says how many.
	var err error = &PartialWrite{Acked: 2, Err: boom}
	var part *PartialWrite
	if !errors.As(err, &part) || part.Acked != 2 || !errors.Is(err, boom) || err.Error() != "boom" {
		t.Errorf("error: %v", err)
	}
}

// The edge of the last stable offset: the message just before it is one of a transaction that
// was aborted, whose marker is written past it, a transaction opened after it being still open.
// Nothing before the last stable offset is left to give, the aborted message being left out:
// the scan reaches its end, proved by what Kafka answers to a fetch of the stretch the poll
// said nothing of (the transaction aborted is in the answer, and the position it ends at is
// the stable offset), not taken from the silence of the poll.
func TestAScanCommittedWhoseLastMessageIsAbortedReachesItsEnd(t *testing.T) {
	fc, cl := fake(t)
	l := newTxLog(t, fc)
	ctx := context.Background()
	mk := func(id string) *kgo.Client {
		c, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.TransactionalID(id), kgo.RecordPartitioner(kgo.ManualPartitioner()))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(c.Close)
		return c
	}
	begin := func(c *kgo.Client, prefix string) {
		t.Helper()
		if err := c.BeginTransaction(); err != nil {
			t.Fatal(err)
		}
		if err := c.ProduceSync(ctx, l.records(prefix, 1)...).FirstErr(); err != nil {
			t.Fatal(err)
		}
	}
	a, b := mk("edge-a"), mk("edge-b")
	begin(a, "aborted")                                         // offset 0
	begin(b, "open")                                            // offset 1
	if err := a.EndTransaction(ctx, kgo.TryAbort); err != nil { // the marker, at 2
		t.Fatal(err)
	}
	stable, _, _ := cl.CommittedOffsets(ctx, []string{"a"})
	if s, _ := stable.Get("a", 0); s != 1 {
		t.Fatalf("last stable offset %d, want 1", s)
	}
	var got scanned
	err := cl.ScanCommitted(ctx, "a", 0, 0, got.add)
	t.Logf("scan: %v, messages %v, markers %v", err, got.messages, got.markers)
	if err != nil || len(got.messages) != 0 {
		t.Errorf("scan: %v, %v", err, got.messages)
	}
	// Once the transaction that holds the stable offset back ends, the end is reached.
	if err := b.EndTransaction(ctx, kgo.TryCommit); err != nil {
		t.Fatal(err)
	}
	got = scanned{}
	if err := cl.ScanCommitted(ctx, "a", 0, 0, got.add); err != nil || len(got.messages) != 1 {
		t.Errorf("after the commit: %v, %v", err, got.messages)
	}
}

// transactionsOf gives two producers that hold transactions of their own, as the edge cases need.
func transactionsOf(t *testing.T, fc *kfake.Cluster, l *txLog) (a, b *kgo.Client, begin func(c *kgo.Client, prefix string)) {
	t.Helper()
	mk := func(id string) *kgo.Client {
		c, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.TransactionalID(id), kgo.RecordPartitioner(kgo.ManualPartitioner()))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(c.Close)
		return c
	}
	begin = func(c *kgo.Client, prefix string) {
		t.Helper()
		if err := c.BeginTransaction(); err != nil {
			t.Fatal(err)
		}
		if err := c.ProduceSync(context.Background(), l.records(prefix, 1)...).FirstErr(); err != nil {
			t.Fatal(err)
		}
	}
	return mk("proof-a"), mk("proof-b"), begin
}

// What comes before the aborted message that ends the stable part of the log is given, and the
// end is then reached the same way: the stretch that the poll was silent on starts after the
// last record given, not at the start of the scan.
func TestAScanCommittedGivesWhatPrecedesAnAbortedTail(t *testing.T) {
	fc, cl := fake(t)
	l := newTxLog(t, fc)
	ctx := context.Background()
	a, b, begin := transactionsOf(t, fc, l)
	l.write("plain", 2)                                         // 0, 1
	begin(a, "aborted")                                         // 2
	begin(b, "open")                                            // 3
	if err := a.EndTransaction(ctx, kgo.TryAbort); err != nil { // the marker, at 4
		t.Fatal(err)
	}
	var got scanned
	if err := cl.ScanCommitted(ctx, "a", 0, 0, got.add); err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(got.messages) != 2 || count(got.messages, "plain") != 2 || got.offsets[len(got.offsets)-1] != 1 {
		t.Errorf("messages %v at %v", got.messages, got.offsets)
	}
	// From the aborted message itself, the same.
	got = scanned{}
	if err := cl.ScanCommitted(ctx, "a", 0, 2, got.add); err != nil || len(got.messages) != 0 {
		t.Errorf("from the aborted message: %v, %v", err, got.messages)
	}
}

// A silence stays a silence when the poll gave nothing and the log still holds something to
// give before the end: Kafka's answer to the fetch of the stretch has the records, and the
// scan does not end on them, whatever the poll said.
func TestAScanCommittedDoesNotEndOnASilenceWhenRecordsAreLeft(t *testing.T) {
	fc, cl := fake(t)
	l := newTxLog(t, fc)
	l.write("plain", 5)
	// The consumer is given empty answers; only a fetch that does not wait (the proof's) is real.
	fc.ControlKey(int16(kmsg.Fetch), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.FetchRequest)
		if r.MaxWaitMillis == 0 {
			return nil, nil, false
		}
		resp := req.ResponseKind().(*kmsg.FetchResponse)
		for _, tp := range r.Topics {
			rt := kmsg.NewFetchResponseTopic()
			rt.Topic, rt.TopicID = tp.Topic, tp.TopicID
			for _, p := range tp.Partitions {
				rp := kmsg.NewFetchResponseTopicPartition()
				rp.Partition, rp.HighWatermark, rp.LastStableOffset = p.Partition, 5, 5
				rt.Partitions = append(rt.Partitions, rp)
			}
			resp.Topics = append(resp.Topics, rt)
		}
		return resp, nil, true
	})
	var got scanned
	err := cl.ScanCommitted(context.Background(), "a", 0, 0, got.add)
	if !errors.Is(err, ErrScanIdle) || len(got.messages) != 0 {
		t.Errorf("scan: %v, %v", err, got.messages)
	}
}
