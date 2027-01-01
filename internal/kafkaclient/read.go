package kafkaclient

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// scanIdle ends a scan when nothing comes for that long: a compacted topic
// or transaction markers leave holes, so the end offset may never be read.
const scanIdle = 1500 * time.Millisecond

// silences counts the polls of a scan that went quiet for scanIdle, whatever the scan
// made of it: a test that says that a scan waited for no silence reads it before and
// after, which no measure of time does on a loaded machine.
var silences atomic.Int64

// Silences is the number of silences that scans have met since the process began.
func Silences() int64 { return silences.Load() }

// ErrScanIdle says that a scan stopped because nothing came for scanIdle
// before the end offset listed at its start: a hole up to the end, or a
// partition that does not answer, which a scan cannot tell apart.
var ErrScanIdle = errors.New("the scan stopped on a silence before the end of the partition")

// ErrConnecting says that a scan stopped on a silence while the connection to the broker
// that leads its partition was not yet made: a dial that goes on, as when a firewall drops the
// packets, where a refusal would have been ErrUnreachable. The error holds the broker (see
// ConnectingBroker) and is also an ErrScanIdle, of which it is a kind: whoever does not tell
// them apart reads it as the silence it was before.
var ErrConnecting = errors.New("no connection to the broker yet")

// notConnected is the ErrConnecting of one broker.
type notConnected struct{ node int32 }

func (e *notConnected) Error() string        { return fmt.Sprintf("%v: broker %d", ErrConnecting, e.node) }
func (e *notConnected) Is(target error) bool { return target == ErrConnecting }
func (e *notConnected) Unwrap() error        { return ErrScanIdle }

// NotConnected is the ErrConnecting of the broker with that node id.
func NotConnected(node int32) error { return &notConnected{node} }

// ConnectingBroker gives the broker of an ErrConnecting.
func ConnectingBroker(err error) (node int32, ok bool) {
	var n *notConnected
	if errors.As(err, &n) {
		return n.node, true
	}
	return 0, false
}

// ErrUnreachable says that a read could not reach the cluster: the connection was refused, or its
// handshake (TLS, SASL) was. franz-go tries again by itself and says nothing, so that, left alone,
// the read waits and meets a silence, which is not that of a partition up to date.
var ErrUnreachable = errors.New("cannot connect to the cluster")

// Scan reads one partition from an offset up to its end offset at the time
// of the call, until fn returns false or ctx ends. Each scan has its own
// connection: it holds no state on the cluster, no group and no commit. It
// returns nil at the end or when fn stops it, ErrScanIdle when it stopped on
// a silence before the end, the error of ctx when ctx ended.
//
// The messages are read as a consumer in read_uncommitted does: those of an
// aborted transaction are read, and a log that ends with the marker of a
// transaction never reaches its end offset (the marker is not given), so the scan
// ends on a silence. That is what the reading of messages on the screen has; a replay
// reads with ScanCommitted.
func (c *Client) Scan(ctx context.Context, topic string, partition int32, from int64, fn func(*kgo.Record) bool) error {
	return c.scan(ctx, topic, partition, from, false, fn)
}

// ScanCommitted is Scan as a consumer in read_committed reads: the messages of an
// aborted transaction are left out, and the end is the last stable offset, before the
// first transaction still open, not the end of the log. The markers of the
// transactions are given, with Attrs.IsControl set and no message in them: they are what
// lets the scan reach its end even when the log ends on one. A silence before that end is
// still ErrScanIdle, never an end, except when Kafka itself shows that nothing is left to
// give before it: the messages that precede the end are those of a transaction aborted, whose
// marker is past the last stable offset, which leaves the poll silent (see nothingLeft).
func (c *Client) ScanCommitted(ctx context.Context, topic string, partition int32, from int64, fn func(*kgo.Record) bool) error {
	return c.scan(ctx, topic, partition, from, true, fn)
}

// ScanCommittedTo is ScanCommitted with the end given by the caller, a last stable offset it
// listed itself, instead of one listed again here: a replay that decides from that offset (a
// lot that ends on it moves the position there) reads up to the same one, even when the
// broker has taken it back since. It returns nil at that end or when fn stops it; a stable
// offset that went back below the end leaves the poll silent, and the silence is ErrScanIdle.
func (c *Client) ScanCommittedTo(ctx context.Context, topic string, partition int32, from, end int64, fn func(*kgo.Record) bool) error {
	return c.scanTo(ctx, topic, partition, from, end, true, fn)
}

func (c *Client) scan(ctx context.Context, topic string, partition int32, from int64, committed bool, fn func(*kgo.Record) bool) error {
	listEnds := c.EndOffsets
	if committed {
		listEnds = c.CommittedOffsets
	}
	ends, partial, err := listEnds(ctx, []string{topic})
	if err != nil {
		return err
	}
	end, ok := ends.Get(topic, partition)
	if !ok {
		if len(partial) > 0 {
			return partial[0]
		}
		return fmt.Errorf("%s/%d: no such partition", topic, partition)
	}
	return c.scanTo(ctx, topic, partition, from, end, committed, fn)
}

// readOptions are the options of a client that a read opens for itself.
func (c *Client) readOptions() ([]kgo.Opt, error) {
	opts, err := Options(c.cfg)
	return append(opts, c.readOpts...), err
}

// scanOptions are the options of the client of a scan of one partition from an offset.
func (c *Client) scanOptions(topic string, partition int32, from int64, committed bool) ([]kgo.Opt, error) {
	opts, err := c.readOptions()
	if err != nil {
		return nil, err
	}
	opts = append(opts,
		kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{topic: {partition: kgo.NewOffset().At(from)}}),
		kgo.FetchMaxWait(500*time.Millisecond),
		kgo.FetchMaxBytes(4<<20),
		kgo.FetchMaxPartitionBytes(2<<20),
	)
	if committed {
		opts = append(opts, kgo.FetchIsolationLevel(kgo.ReadCommitted()), kgo.KeepControlRecords())
	}
	return opts, nil
}

func (c *Client) scanTo(ctx context.Context, topic string, partition int32, from, end int64, committed bool, fn func(*kgo.Record) bool) error {
	if from >= end {
		return nil
	}
	opts, err := c.scanOptions(topic, partition, from, committed)
	if err != nil {
		return err
	}
	watch := &reach{seeds: len(c.cfg.Bootstrap)}
	cl, err := kgo.NewClient(append(opts, kgo.WithHooks(watch))...)
	if err != nil {
		return err
	}
	defer cl.Close()
	return c.pollScan(ctx, cl, watch, topic, partition, from, end, committed, fn)
}

// Reader reads partitions of one cluster one after the other on a single client, which it keeps
// between them: a reading of every partition of a topic that opened a client for each (a TLS
// handshake each) would open one for each of a thousand partitions. It reads as Scan does, up to an end
// the caller listed, and is not for concurrent use: a reading that goes several at a time has a
// Reader for each.
type Reader struct {
	c  *Client
	cl *kgo.Client // opened by the first scan
	w  *reach
	// known are the partitions the client consumes: one that is left is paused, not removed (see ScanTo).
	known map[topicPartition]bool
}

type topicPartition struct {
	topic     string
	partition int32
}

// NewReader gives a Reader; its client is opened by its first scan, and closed by Close.
func (c *Client) NewReader() *Reader { return &Reader{c: c} }

// ScanTo is Scan up to the end offset end, which the caller listed (see Client.EndOffsets), not one
// listed again here. The partition is left when it returns, the client stays. A partition left is
// paused, not removed: removing it cuts the fetch in flight, and franz-go cuts it by closing the
// connection, so the next scans dialed again (proved by the closing log of
// TestAReaderReadsPartitionsOnOneConnection, R34 A4).
func (r *Reader) ScanTo(ctx context.Context, topic string, partition int32, from, end int64, fn func(*kgo.Record) bool) error {
	if from >= end {
		return nil
	}
	tp := topicPartition{topic, partition}
	switch {
	case r.cl == nil:
		opts, err := r.c.scanOptions(topic, partition, from, false)
		if err != nil {
			return err
		}
		r.w = &reach{seeds: len(r.c.cfg.Bootstrap)}
		if r.cl, err = kgo.NewClient(append(opts, kgo.WithHooks(r.w))...); err != nil {
			r.cl = nil
			return err
		}
		r.known = map[topicPartition]bool{}
	case r.known[tp]:
		r.cl.ResumeFetchPartitions(map[string][]int32{topic: {partition}})
		r.cl.SetOffsets(map[string]map[int32]kgo.EpochOffset{topic: {partition: {Epoch: -1, Offset: from}}})
	default:
		r.cl.AddConsumePartitions(map[string]map[int32]kgo.Offset{topic: {partition: kgo.NewOffset().At(from)}})
	}
	r.known[tp] = true
	defer r.cl.PauseFetchPartitions(map[string][]int32{topic: {partition}})
	return r.c.pollScan(ctx, r.cl, r.w, topic, partition, from, end, false, fn)
}

// Close closes the client of the Reader.
func (r *Reader) Close() {
	if r.cl != nil {
		r.cl.Close()
		r.cl = nil
	}
}

// pollScan reads one partition on a client that consumes it from from, up to end.
func (c *Client) pollScan(ctx context.Context, cl *kgo.Client, watch *reach, topic string, partition int32, from, end int64, committed bool, fn func(*kgo.Record) bool) error {
	last := from - 1 // the offset of the last record given
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		poll, cancel := context.WithTimeout(ctx, scanIdle)
		fetches := cl.PollFetches(poll)
		quiet := poll.Err() != nil
		cancel()
		var failure error
		fetches.EachError(func(_ string, _ int32, err error) {
			if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
				failure = err
			}
		})
		if failure != nil {
			return failure
		}
		if fetches.NumRecords() == 0 {
			// The poll ends on ctx too, and franz-go then gives a fetch holding
			// its error: that is no end of the log.
			if err := ctx.Err(); err != nil {
				return err
			}
			if quiet {
				silences.Add(1)
				// Nothing came for scanIdle before the end: a hole, or a partition that
				// does not answer. Never taken for the end, unless Kafka says that
				// nothing is left to give.
				if committed {
					if _, none, _ := c.nothingLeft(ctx, topic, partition, last+1, end, true, proofRounds); none {
						return nil
					}
				}
				if err := ctx.Err(); err != nil {
					return err
				}
				// A silence of a connection that is refused is no silence of the partition.
				leaders := c.leadersOf(ctx, topic, partition)
				if err := watch.failure(leaders); err != nil {
					return err
				}
				// Nor is it one when the connection to the leader is not made yet.
				if err := watch.connecting(leaders); err != nil {
					return err
				}
				return ErrScanIdle
			}
			continue // an answer with nothing in it (the messages of an aborted transaction)
		}
		done := false
		fetches.EachRecord(func(r *kgo.Record) {
			// A batch is given whole to the callback: once the context has ended, the rest of it
			// must not be judged (the caller's budget fell), and the scan says why it stopped.
			if done || ctx.Err() != nil {
				return
			}
			if r.Topic != topic || r.Partition != partition {
				return // what a Reader left of the partition it read before
			}
			if r.Offset >= end || !fn(r) {
				done = true
				return
			}
			last = r.Offset
			done = r.Offset == end-1
		})
		if done {
			return nil
		}
	}
}

// The proof that a scan in read_committed has nothing left (see nothingLeft) is a few
// fetches of the stretch the poll was silent on, bounded: the stretch is that of the batches
// of aborted transactions, between the last record given and the last stable offset.
const (
	proofBudget = 10 * time.Second
	proofRounds = 16
	leftRounds  = 4 // for the question that nobody asked (NothingLeft): about 6 MiB at a time
	proofBytes  = 2 << 20
	proofFirst  = 64 << 10 // the first fetch: most often its first batch answers, there is a record to give
)

// nothingLeft asks Kafka whether a consumer in read_committed has nothing more to give
// from an offset up to end, the last stable offset, after a poll that said nothing.
//
// A silent poll does not tell: franz-go moves its position over the batches of an aborted
// transaction without giving any fetch to the caller, and when the marker that ends that
// transaction is past the last stable offset (another transaction is still open), nothing
// ever follows. The position it reaches is not exposed. So the stretch is fetched once more,
// by a request of our own to the leader of the partition, and read by the code of franz-go
// that reads its fetches (ProcessFetchPartition: the transactions aborted that the broker
// lists, the batches, their offsets), which answers where the position gets to. The scan is
// at its end when that is the end offset or past it, with nothing to give met before it.
//
// Nothing less is a proof: a broker that does not answer, a request that fails, an answer
// that makes no progress or still holds a record to give, and the result is false, the
// silence staying a silence. sure tells whether the question was answered: false for a broker that
// did not answer, an error, a delay or a bound reached (rounds fetches), true for a record found (none
// false) as for the proof (none true). to is how far the stretch was read with nothing to give: the offset
// of the record found, from when nothing was read, 0 when the log does not hold what was asked any more. markers keeps the markers of
// transactions among what is left to give (the scan is given them); a consumer never is, so the question
// of NothingLeft skips them.
func (c *Client) nothingLeft(ctx context.Context, topic string, partition int32, from, end int64, markers bool, rounds int) (to int64, none, sure bool) {
	ctx, cancel := context.WithTimeout(ctx, proofBudget)
	defer cancel()
	meta, err := c.adm.Metadata(ctx, topic)
	if err != nil {
		return from, false, false
	}
	detail, ok := meta.Topics[topic]
	if !ok || detail.Err != nil {
		if !markers {
			c.noteLeftDenied(topic, partition, detail.Err)
		}
		return from, false, false
	}
	led, ok := detail.Partitions[partition]
	if !ok || led.Err != nil || led.Leader < 0 {
		return from, false, false
	}
	decompressor := kgo.DefaultDecompressor()
	pos := from
	for round := 0; pos < end; round++ {
		if round == rounds {
			return pos, false, false
		}
		req := kmsg.NewPtrFetchRequest()
		size := int32(proofBytes)
		if round == 0 {
			size = proofFirst
		}
		req.MaxBytes, req.IsolationLevel = proofBytes, 1 // read_committed
		rt := kmsg.NewFetchRequestTopic()
		rt.Topic, rt.TopicID = topic, detail.ID
		rp := kmsg.NewFetchRequestTopicPartition()
		rp.Partition, rp.FetchOffset, rp.PartitionMaxBytes = partition, pos, size
		rt.Partitions = append(rt.Partitions, rp)
		req.Topics = append(req.Topics, rt)
		resp, err := c.cl.Broker(int(led.Leader)).RetriableRequest(ctx, req)
		if err != nil {
			return pos, false, false
		}
		answer, ok := resp.(*kmsg.FetchResponse)
		if !ok || kerr.ErrorForCode(answer.ErrorCode) != nil || len(answer.Topics) != 1 || len(answer.Topics[0].Partitions) != 1 {
			return pos, false, false
		}
		got := answer.Topics[0].Partitions[0]
		fp, next := kgo.ProcessFetchPartition(kgo.ProcessFetchPartitionOpts{
			KeepControlRecords: true,
			Offset:             pos,
			IsolationLevel:     kgo.ReadCommitted(),
			Topic:              topic,
			Partition:          partition,
		}, &got, decompressor, nil)
		if got.Partition != partition {
			return pos, false, false
		}
		if fp.Err != nil {
			if !markers {
				c.noteLeftDenied(topic, partition, fp.Err)
			}
			// A position under the start of the log (its messages purged) is an answer: nothing is there to read from it, and it is not a failure to ask again.
			if errors.Is(fp.Err, kerr.OffsetOutOfRange) {
				return 0, false, pos == from // further on, the log was cut back since: that says nothing of from
			}
			return pos, false, false
		}
		for _, r := range fp.Records {
			if r.Offset < end && (markers || !r.Attrs.IsControl()) {
				return r.Offset, false, true // something to give that the poll did not give
			}
		}
		if next <= pos {
			return pos, false, false
		}
		pos = next
	}
	return min(pos, end), true, true
}

type partRef struct {
	topic     string
	partition int32
}

// noteLeftDenied keeps that the broker refused the reading of a partition (an error of authorization), for LeftDenied.
func (c *Client) noteLeftDenied(topic string, partition int32, err error) {
	if errors.Is(err, kerr.TopicAuthorizationFailed) {
		c.leftDenied.Store(partRef{topic, partition}, true)
	}
}

// LeftDenied says whether the last question of NothingLeft on a partition was refused for lack of the right to read it.
func (c *Client) LeftDenied(topic string, partition int32) bool {
	_, ok := c.leftDenied.Load(partRef{topic, partition})
	return ok
}

// NothingLeft asks whether a consumer in read_committed that stands at from has nothing to read up to end, the last
// stable offset: the markers of transactions, which it is never given, are not something to read. sure is false when
// the question got no answer (no leader, error, delay, bound), and none is then false too. Whatever the answer, there is
// nothing to read between from and to (what is to be read is at to, when there is something): the next question starts at
// to, so that a long stretch is read once, a little at a time. A to under from says that the log was purged or cut back. Nobody asked for this reading: it is not made on a
// cluster whose messages are closed (messages.enabled), and it keeps nothing of what it fetches.
func (c *Client) NothingLeft(ctx context.Context, topic string, partition int32, from, end int64) (to int64, none, sure bool) {
	if !c.cfg.MessagesEnabled() {
		return from, false, false
	}
	c.leftDenied.Delete(partRef{topic, partition}) // the refusal of an earlier question says nothing of this one
	return c.nothingLeft(ctx, topic, partition, from, end, false, leftRounds)
}

// ScanOne reads the message at an offset, or says why it cannot: the error of ctx when ctx ended
// before a message came.
func (c *Client) ScanOne(ctx context.Context, topic string, partition int32, offset int64) error {
	opts, err := c.readOptions()
	if err != nil {
		return err
	}
	opts = append(opts, kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{topic: {partition: kgo.NewOffset().At(offset)}}), kgo.FetchMaxBytes(1<<20))
	watch := &reach{seeds: len(c.cfg.Bootstrap)}
	cl, err := kgo.NewClient(append(opts, kgo.WithHooks(watch))...)
	if err != nil {
		return err
	}
	defer cl.Close()
	for ctx.Err() == nil {
		poll, cancel := context.WithTimeout(ctx, scanIdle)
		fetches := cl.PollRecords(poll, 1)
		cancel()
		var failure error
		fetches.EachError(func(_ string, _ int32, err error) {
			if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
				failure = err
			}
		})
		if failure != nil {
			return failure
		}
		if fetches.NumRecords() > 0 {
			return nil
		}
		if err := watch.failure(c.leadersOf(ctx, topic, partition)); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// Bounds of a tail: a tail on a busy topic must not read it all. A fetch is
// taken at most once per tailPace, of tailBytes at most: what is written faster
// than that falls behind instead of weighing on the brokers.
const (
	tailPace  = 500 * time.Millisecond
	tailBytes = 512 << 10
)

// Tail reads a topic from its end until fn returns false or ctx ends, on its
// own connection, without a group or a commit.
func (c *Client) Tail(ctx context.Context, topic string, fn func(*kgo.Record) bool) error {
	return c.tail(ctx, topic, -1, fn)
}

// TailPartition is Tail of one partition of the topic: only that partition is fetched, so that the follow of
// one partition of a busy topic does not read the others.
func (c *Client) TailPartition(ctx context.Context, topic string, partition int32, fn func(*kgo.Record) bool) error {
	if partition < 0 {
		return fmt.Errorf("kafkaclient: partition %d", partition)
	}
	return c.tail(ctx, topic, partition, fn)
}

// tail reads a topic, or one partition of it (partition 0 or more), from its end.
func (c *Client) tail(ctx context.Context, topic string, partition int32, fn func(*kgo.Record) bool) error {
	opts, err := c.readOptions()
	if err != nil {
		return err
	}
	consume := kgo.ConsumeTopics(topic)
	if partition >= 0 {
		consume = kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{topic: {partition: kgo.NewOffset().AtEnd()}})
	}
	opts = append(opts,
		consume,
		kgo.ConsumeResetOffset(kgo.NewOffset().AtEnd()),
		kgo.FetchMaxWait(tailPace),
		kgo.FetchMaxBytes(tailBytes),
		kgo.FetchMaxPartitionBytes(tailBytes),
	)
	watch := &reach{seeds: len(c.cfg.Bootstrap)}
	cl, err := kgo.NewClient(append(opts, kgo.WithHooks(watch))...)
	if err != nil {
		return err
	}
	defer cl.Close()
	for {
		// A poll that waits for ever would not see a connection that is refused: it is cut at each
		// silence to look.
		poll, cancelPoll := context.WithTimeout(ctx, scanIdle)
		fetches := cl.PollFetches(poll)
		cancelPoll()
		if err := ctx.Err(); err != nil {
			return err
		}
		var failure error
		fetches.EachError(func(_ string, _ int32, err error) {
			if !errors.Is(err, context.DeadlineExceeded) {
				failure = err
			}
		})
		if failure != nil {
			return failure
		}
		if fetches.NumRecords() == 0 {
			if err := watch.failure(c.leadersOf(ctx, topic, partition)); err != nil {
				return err
			}
		}
		more := true
		fetches.EachRecord(func(r *kgo.Record) {
			more = more && fn(r)
		})
		if !more {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(tailPace):
		}
	}
}

// OffsetAfter gives the first offset of a partition at or after a date (ms),
// the end offset when there is none.
// OffsetsAfter gives, for each partition of topics, the first offset at or
// after ms (kadm answers the end offset where none follows), in one listing:
// a reset of a group to a date asks thousands of partitions. Partitions in
// error are absent; the error is non-nil only when nothing could be listed.
func (c *Client) OffsetsAfter(ctx context.Context, topics []string, ms int64) (Offsets, error) {
	if len(topics) == 0 {
		return Offsets{}, nil // kadm would list every topic
	}
	out, _, err := listed(c.adm.ListOffsetsAfterMilli(ctx, ms, topics...))
	return out, err
}

func (c *Client) OffsetAfter(ctx context.Context, topic string, partition int32, ms int64) (int64, error) {
	listed, err := c.adm.ListOffsetsAfterMilli(ctx, ms, topic)
	if err != nil {
		return 0, err
	}
	l, ok := listed.Lookup(topic, partition)
	if !ok {
		return 0, fmt.Errorf("%s/%d: no such partition", topic, partition)
	}
	if l.Err != nil {
		return 0, l.Err
	}
	return l.Offset, nil
}
