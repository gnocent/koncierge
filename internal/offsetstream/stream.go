// Package offsetstream reads the internal topic __consumer_offsets as a
// stream, from its end, and keeps in bounded memory what the coordinators write
// there: for every group the last offset committed by partition and when, the
// commit rate, the generation, the members and the rebalances.
//
// The topic has no public format; this package reads the versions seen on
// Kafka 3.9 and 4.4: keys 0 and 1 (a commit, values 0 to 4), key 2 (the
// metadata of a classic group, values 0 to 4). Any other key (the records of
// the consumer protocol of KIP-848 among them) is counted and left. A value of
// an unknown version makes that group Untracked and nothing more: the caller
// reads it by its other sources.
//
// A stream is only as good as the right to read: without Read on the topic
// Kafka refuses, and the state says Denied. The caller starts the stream before
// it describes the groups, so that nothing written after the description is
// missed, and gives what it describes to Seed, which never replaces what the
// stream read. A stream starts from the end of the topic and keeps nothing on
// disk: what was written before it started, or while a stream was restarted, is
// not in it, and the caller reads that with its other sources.
package offsetstream

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/clock"
)

// Stream is the reading of __consumer_offsets for one cluster. Its methods are
// safe for concurrent use; they never wait for more than the application of a
// small chunk of records.
type Stream struct {
	st    *state
	clock clock.Clock
	cl    *kgo.Client

	cancel context.CancelFunc
	wg     sync.WaitGroup
	once   sync.Once
}

// Start opens a consumer without a group on __consumer_offsets, from the end of
// the topic, and reads it until Close or the end of ctx. opts are the options of
// the connection (brokers, TLS, SASL); the ones that choose what to consume are
// set here. The reading is read_committed, so that a transaction aborted by a
// Streams application leaves no offset behind.
func Start(ctx context.Context, opts []kgo.Opt, o Options) (*Stream, error) {
	if o.Clock == nil {
		o.Clock = clock.Real{}
	}
	s := &Stream{clock: o.Clock}
	s.st = newState(o.Logger, o.Clock.Now())
	all := append(append([]kgo.Opt(nil), opts...),
		kgo.ConsumeTopics(Topic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtEnd()),
		kgo.FetchMaxWait(500*time.Millisecond),
		kgo.FetchIsolationLevel(kgo.ReadCommitted()),
		kgo.WithHooks(&fetchHook{s}),
	)
	cl, err := kgo.NewClient(all...)
	if err != nil {
		return nil, fmt.Errorf("consumer %s: %w", Topic, err)
	}
	s.cl = cl
	ctx, s.cancel = context.WithCancel(ctx)
	s.wg.Add(2)
	go func() { defer s.wg.Done(); s.run(ctx) }()
	go func() { defer s.wg.Done(); s.findLeaders(ctx) }()
	return s, nil
}

// fetchHook notes the fetches the brokers answer, even the empty ones, which
// the client does not hand to the loop.
type fetchHook struct{ s *Stream }

const fetchKey = 1

func (h *fetchHook) OnBrokerRead(meta kgo.BrokerMetadata, key int16, _ int, _, _ time.Duration, err error) {
	if key == fetchKey && err == nil {
		h.s.st.fetched(h.s.clock.Now(), meta.NodeID)
	}
}

// findLeaders tells the state which brokers lead a partition of the topic: the
// stream is positioned, and live, once each of them has answered a fetch. Until
// then a record written to a partition of a broker that has not answered yet
// could still be missed, from the end of the topic.
func (s *Stream) findLeaders(ctx context.Context) {
	req := kmsg.NewPtrMetadataRequest()
	t := kmsg.NewMetadataRequestTopic()
	t.Topic = kmsg.StringPtr(Topic)
	req.Topics = append(req.Topics, t)
	var leaders []int32
	if resp, err := req.RequestWith(ctx, s.cl); err == nil {
		seen := map[int32]bool{}
		for _, t := range resp.Topics {
			for _, p := range t.Partitions {
				if p.ErrorCode == 0 && !seen[p.Leader] {
					seen[p.Leader] = true
					leaders = append(leaders, p.Leader)
				}
			}
		}
	}
	s.st.setLeaders(leaders)
}

// Waits before the reading starts again after an error, and the time without
// error that clears it. Variables, for the tests.
var (
	// The refusal to read is likely to stay, and each new fetch is a refusal that the authorizer of
	// every broker logs: ask again rarely. A right given in the meantime is found at the next try.
	deniedRetry = 5 * time.Minute
	errorRetry  = 5 * time.Second
	// Long enough for an empty fetch (FetchMaxWait) to be answered twice.
	probeWait = 1500 * time.Millisecond
)

func (s *Stream) run(ctx context.Context) {
	defer s.st.close()
	// the context may have ended without Close: the client goes with it
	defer s.shutdown()
	for {
		fetches := s.cl.PollFetches(ctx)
		if ctx.Err() != nil || fetches.IsClientClosed() {
			return
		}
		now := s.clock.Now()
		fetches.EachPartition(func(p kgo.FetchTopicPartition) {
			bound := p.LastStableOffset
			if bound < 0 {
				bound = p.HighWatermark
			}
			s.st.apply(p.Partition, p.Records, bound, now)
		})
		// The client hands an error back at each poll and fetches again at once: a
		// loop that goes on polling against a refusal sends thousands of requests
		// a second (measured on kfake: 80 000). Stop polling and fetching for a
		// while instead. Nothing is lost, the position stays.
		if errs := fetches.Errors(); len(errs) > 0 {
			wait := errorRetry
			if s.st.fail(errs, now) {
				wait = deniedRetry
			}
			s.cl.PauseFetchTopics(Topic)
			t := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-t.C:
			}
			s.discardWaiting(ctx)
			s.st.probe(s.clock.Now())
			s.cl.ResumeFetchTopics(Topic)
		}
	}
}

// discardWaiting drops what the client holds from before the pause. On a cluster each broker answers
// the fetches that were out when the first refusal came, and its answer waits in the client: with the
// topic paused a poll drops it, whereas after the resume it would be read as a refusal of the new try
// and the stream would wait again, once for each broker. It is called with the topic paused.
func (s *Stream) discardWaiting(ctx context.Context) {
	for i := 0; i < 8; i++ { // the answers that were out are in long ago: a few rounds are plenty
		pctx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
		f := s.cl.PollFetches(pctx)
		cancel()
		if ctx.Err() != nil || f.IsClientClosed() || errors.Is(f.Err0(), context.DeadlineExceeded) {
			return // nothing was waiting any more
		}
	}
}

// isDenied tells the refusal of Kafka to let the account read the topic.
func isDenied(err error) bool {
	return errors.Is(err, kerr.TopicAuthorizationFailed) || errors.Is(err, kerr.ClusterAuthorizationFailed)
}

// shutdown ends the context of the loop, then the client.
func (s *Stream) shutdown() {
	s.once.Do(func() {
		s.cancel()
		s.cl.Close()
	})
}

// Close stops the reading and waits for it to end. It is safe to call more than
// once and from several goroutines, and it does not wait for a broker: the
// context of the loop ends first.
func (s *Stream) Close() {
	s.shutdown()
	s.wg.Wait()
}

// Status is the state and the diagnosis of the stream.
func (s *Stream) Status() Status {
	now := s.clock.Now()
	s.st.mu.Lock() // the clock alone may end a cap
	s.st.settle(now.UnixMilli())
	s.st.mu.Unlock()
	s.st.mu.RLock()
	defer s.st.mu.RUnlock()
	return s.st.status(now)
}

// Group is what the stream holds of one group.
func (s *Stream) Group(name string) (GroupInfo, bool) { return s.st.group(name, s.clock.Now()) }

// PerMinuteAll gives, for every group that has commits in the window, the commits by minute (as GroupInfo.PerMinute).
func (s *Stream) PerMinuteAll() map[string][]uint32 { return s.st.perMinuteAll(s.clock.Now()) }

// ClearAdvances forgets when the positions of a group moved forward, and does not count what the
// commits written up to a few seconds after now will make: the positions were written by Koncierge.
func (s *Stream) ClearAdvances(group string, now time.Time) {
	s.st.clearAdvances(group, now.UnixMilli())
}

// Commits copies the last offsets committed by a group, in no order. ok is false
// when the stream does not hold the group, or holds it as CommitsUntracked: the
// offsets are then to be read elsewhere.
func (s *Stream) Commits(group string) (commits []PartitionCommit, ok bool) {
	return s.st.commitsOf(group)
}

// Reprocess gives the sum of the jumps of the last advance of the held partitions of a group (offsets, the window of
// reprocessing after a hard stop) and the mean time between two of their commits (ms), 0 when none has a gap. ok is as for
// Commits.
func (s *Stream) Reprocess(group string) (jumps uint64, everyMs int64, ok bool) {
	return s.st.reprocessOf(group)
}

// Advances gives, for each partition of a group whose offset a commit moved forward, when it last
// did, in no order: a partition absent was not seen to move since the stream held it (or since the
// advances were forgotten, see GroupInfo.AdvancesSince). ok is as for Commits.
func (s *Stream) Advances(group string) (advances []PartitionAdvance, ok bool) {
	return s.st.advancesOf(group)
}

// RebalancesSince gives the rebalances with a Seq above seq, all groups
// together, in the order they were read. The lists are bounded: a caller that
// does not come back often enough loses the oldest, counted in
// Status.Dropped.Rebalances.
func (s *Stream) RebalancesSince(seq uint64) []Rebalance { return s.st.rebalancesSince(seq) }

// RewindsSince gives the commits that put a position back (below the offset the stream held for the
// partition), with a Seq above seq, all groups together, in the order they were read. Only what is
// read once the stream is positioned counts: a first commit of a partition has nothing to be below.
// The list is bounded: a caller that does not come back often enough loses the oldest.
func (s *Stream) RewindsSince(seq uint64) []Rewind { return s.st.rewindsSince(seq) }

// ForgetsSince gives the aggregates of null values (the positions that disappeared) with a Seq above seq, all
// groups together, and the number of aggregates above seq lost for want of room: a caller that sees any says
// "at least". Same bounds as RewindsSince; the last aggregate may still be open, the caller takes
// those that are old enough.
func (s *Stream) ForgetsSince(seq uint64) ([]Forgotten, uint64) { return s.st.forgetsSince(seq) }

// Seed gives the membership of a group as another source saw it at observedAt
// (DescribeGroups). It is taken only if the stream has not read the metadata of
// the group, and reports whether it was: what the stream read is never replaced.
// A seed makes no rebalance; the next generation read in the stream is compared
// with it, unless it was written before observedAt, in which case the seed
// already shows it.
func (s *Stream) Seed(group string, m Membership, observedAt time.Time) bool {
	return s.st.seed(group, m, observedAt, s.clock.Now())
}

// ObserveState tells the stream the state a group was seen in (the state of
// DescribeGroups, at each cycle of the caller). It dates the beginning of a
// rebalance from below, which gives the duration of the Rebalance read after.
func (s *Stream) ObserveState(group, state string) {
	s.st.observe(group, state, s.clock.Now())
}
