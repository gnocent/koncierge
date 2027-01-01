package kafkaclient

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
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
	pad   string // written after each message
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
		out[i] = &kgo.Record{Topic: "a", Partition: 0, Value: fmt.Appendf(nil, "%s-%d%s", prefix, l.n, l.pad)}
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

// A consumer stands below a transaction aborted and ended: its messages are never given, and the marker that closes it
// is no message either. NothingLeft says there is nothing to read up to the last stable offset, though the marker
// stands before it; it says no when a message validated comes after it, and says yes when another transaction is
// still open (its messages are past the last stable offset).
func TestNothingLeftAfterAnAbortedTransaction(t *testing.T) {
	ctx := context.Background()
	stableOf := func(t *testing.T, cl *Client) int64 {
		t.Helper()
		stable, _, _ := cl.CommittedOffsets(ctx, []string{"a"})
		s, _ := stable.Get("a", 0)
		return s
	}
	t.Run("aborted and ended", func(t *testing.T) {
		fc, cl := fake(t)
		l := newTxLog(t, fc)
		l.transaction("aborted", 3, &tryAbort) // 0 to 2, the marker at 3
		end := stableOf(t, cl)
		if end != 4 {
			t.Fatalf("last stable offset %d, want 4", end)
		}
		if _, none, sure := cl.NothingLeft(ctx, "a", 0, 0, end); !none || !sure {
			t.Errorf("none %v, sure %v", none, sure)
		}
		// The proof of a scan keeps the markers among what is left, and is not made for this.
		if _, none, sure := cl.nothingLeft(ctx, "a", 0, 0, end, true, proofRounds); none || !sure {
			t.Errorf("with the markers: none %v, sure %v", none, sure)
		}
	})
	t.Run("another transaction open", func(t *testing.T) {
		fc, cl := fake(t)
		l := newTxLog(t, fc)
		l.transaction("aborted", 2, &tryAbort) // 0, 1, the marker at 2
		l.transaction("open", 2, nil)          // 3, 4
		end := stableOf(t, cl)
		if end != 3 {
			t.Fatalf("last stable offset %d, want 3", end)
		}
		if _, none, sure := cl.NothingLeft(ctx, "a", 0, 0, end); !none || !sure {
			t.Errorf("none %v, sure %v", none, sure)
		}
	})
	t.Run("a message validated after it", func(t *testing.T) {
		fc, cl := fake(t)
		l := newTxLog(t, fc)
		l.transaction("aborted", 2, &tryAbort) // 0, 1, the marker at 2
		l.write("plain", 1)                    // 3
		end := stableOf(t, cl)
		if to, none, sure := cl.NothingLeft(ctx, "a", 0, 0, end); none || !sure || to != 3 {
			t.Errorf("none %v, sure %v, at %d, want the message at 3", none, sure, to)
		}
	})
	t.Run("a stretch longer than the first fetch", func(t *testing.T) {
		fc, cl := fake(t)
		l := newTxLog(t, fc)
		b := make([]byte, proofFirst)
		_, _ = rand.Read(b)
		l.pad = base64.StdEncoding.EncodeToString(b) // no compression brings it under the first fetch
		l.transaction("long", 1, &tryAbort)
		l.transaction("longer", 1, &tryAbort)
		var fetches atomic.Int32
		fc.ControlKey(int16(kmsg.Fetch), func(kmsg.Request) (kmsg.Response, error, bool) {
			fetches.Add(1)
			fc.KeepControl()
			return nil, nil, false
		})
		if _, none, sure := cl.NothingLeft(ctx, "a", 0, 0, stableOf(t, cl)); !none || !sure || fetches.Load() != 2 {
			t.Errorf("none %v, sure %v, %d fetches, want a small one then the rest", none, sure, fetches.Load())
		}
	})
	t.Run("a stretch too long for a question", func(t *testing.T) {
		fc, cl := fake(t)
		l := newTxLog(t, fc)
		for i := range 5 {
			l.transaction(fmt.Sprintf("aborted-%d", i), 1, &tryAbort) // two batches each: the message, then the marker
		}
		end := stableOf(t, cl)
		var fetches atomic.Int32
		fc.ControlKey(int16(kmsg.Fetch), func(kreq kmsg.Request) (kmsg.Response, error, bool) {
			fetches.Add(1)
			fc.KeepControl()
			kreq.(*kmsg.FetchRequest).Topics[0].Partitions[0].PartitionMaxBytes = 1 // one batch at a time
			return nil, nil, false
		})
		// Each question goes on from where the last one stopped: ten batches in three questions of four fetches, none read twice.
		var at []int64
		for from, none := int64(0), false; !none && len(at) < 9; {
			to, n, sure := cl.NothingLeft(ctx, "a", 0, from, end)
			if n != sure || to <= from {
				t.Fatalf("from %d: to %d, none %v, sure %v", from, to, n, sure)
			}
			at, from, none = append(at, to), to, n
		}
		if !slices.Equal(at, []int64{4, 8, 10}) || fetches.Load() != 10 {
			t.Errorf("read up to %v in %d fetches, want 4, 8 then 10 in 10", at, fetches.Load())
		}
	})
	t.Run("a log cut back in the middle of a question", func(t *testing.T) {
		fc, cl := fake(t)
		l := newTxLog(t, fc)
		l.transaction("aborted", 1, &tryAbort)
		l.transaction("again", 1, &tryAbort)
		end := stableOf(t, cl)
		var fetches atomic.Int32
		fc.ControlKey(int16(kmsg.Fetch), func(kreq kmsg.Request) (kmsg.Response, error, bool) {
			fc.KeepControl()
			req := kreq.(*kmsg.FetchRequest)
			if fetches.Add(1) > 1 {
				return refusedFetch(req, kerr.OffsetOutOfRange.Code), nil, true
			}
			req.Topics[0].Partitions[0].PartitionMaxBytes = 1 // one batch at a time
			return nil, nil, false
		})
		// The position asked existed, the one reached does not: that says nothing of what is left, and it is asked again.
		if to, none, sure := cl.NothingLeft(ctx, "a", 0, 0, end); none || sure || to != 0 || fetches.Load() != 2 {
			t.Errorf("to %d, none %v, sure %v, %d fetches", to, none, sure, fetches.Load())
		}
	})
	t.Run("the messages of the cluster are closed", func(t *testing.T) {
		fc, cl := fake(t)
		l := newTxLog(t, fc)
		l.transaction("aborted", 2, &tryAbort)
		end := stableOf(t, cl)
		var fetches atomic.Int32
		fc.ControlKey(int16(kmsg.Fetch), func(kmsg.Request) (kmsg.Response, error, bool) {
			fetches.Add(1)
			return nil, nil, false
		})
		closed := false
		cl.cfg.Messages.Enabled = &closed
		if _, none, sure := cl.NothingLeft(ctx, "a", 0, 0, end); none || sure || fetches.Load() != 0 {
			t.Errorf("none %v, sure %v, %d fetches: the messages are closed", none, sure, fetches.Load())
		}
	})
	t.Run("a partition that does not exist", func(t *testing.T) {
		_, cl := fake(t)
		if _, none, sure := cl.NothingLeft(ctx, "a", 7, 0, 4); none || sure {
			t.Errorf("none %v, sure %v", none, sure)
		}
	})
}

// The refusal of the broker is said of the last question alone: a passing error after it is no refusal.
func TestNothingLeftSaysTheRefusalOfTheLastQuestionOnly(t *testing.T) {
	fc, cl := fake(t)
	l := newTxLog(t, fc)
	l.write("plain", 3)
	var code atomic.Int32
	fc.ControlKey(int16(kmsg.Fetch), func(kreq kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		return refusedFetch(kreq.(*kmsg.FetchRequest), int16(code.Load())), nil, true
	})
	for _, c := range []struct {
		err    *kerr.Error
		denied bool
	}{{kerr.TopicAuthorizationFailed, true}, {kerr.NotLeaderForPartition, false}, {kerr.TopicAuthorizationFailed, true}, {kerr.OffsetOutOfRange, false}} {
		code.Store(int32(c.err.Code))
		to, _, sure := cl.NothingLeft(context.Background(), "a", 0, 1, 3)
		if gone := errors.Is(c.err, kerr.OffsetOutOfRange); sure != gone || (to == 0) != gone {
			t.Errorf("%s: read up to %d, sure %v; a log that does not hold the position any more is an answer", c.err.Message, to, sure)
		}
		if got := cl.LeftDenied("a", 0); got != c.denied {
			t.Errorf("%s: refused %v, want %v", c.err.Message, got, c.denied)
		}
	}
	// The refusal of a reading that a person asked for does not hold back the question asked at each cycle.
	code.Store(int32(kerr.TopicAuthorizationFailed.Code))
	if _, _, _ = cl.nothingLeft(context.Background(), "a", 0, 1, 3, true, 1); cl.LeftDenied("a", 0) {
		t.Error("the refusal of a reading asked for by a person is kept for the question of the collector")
	}
}

// refusedFetch answers every partition of a fetch with an error.
func refusedFetch(req *kmsg.FetchRequest, code int16) *kmsg.FetchResponse {
	resp := req.ResponseKind().(*kmsg.FetchResponse)
	for _, t := range req.Topics {
		rt := kmsg.NewFetchResponseTopic()
		rt.Topic, rt.TopicID = t.Topic, t.TopicID
		for _, p := range t.Partitions {
			rp := kmsg.NewFetchResponseTopicPartition()
			rp.Partition, rp.ErrorCode = p.Partition, code
			rt.Partitions = append(rt.Partitions, rp)
		}
		resp.Topics = append(resp.Topics, rt)
	}
	return resp
}
