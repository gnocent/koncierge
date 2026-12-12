package metalog

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/clock"
	"koncierge/internal/kafkaclient"
)

// Topic is the log of the metadata of a KRaft cluster, and TopicID its id,
// which a Fetch to a controller names (Kafka's Uuid.METADATA_TOPIC_ID).
const Topic = "__cluster_metadata"

var TopicID = [16]byte{15: 1}

// The rights that the controllers ask for, in the words of an operator: the Fetch of the
// log is authorized as ClusterAction and DescribeQuorum as Describe, on the cluster
// resource of the listener of the controllers (the probe of the version 9; the fact 1b(1) of
// the bench is to confirm it).
const (
	RightFetch    = "ClusterAction"
	RightDescribe = "Describe"
)

// State is what the reader can be trusted for.
type State int

const (
	// Starting: no fetch has been answered yet.
	Starting State = iota
	// Live: fetches are answered and nothing is refused.
	Live
	// Denied: the controller refuses the account (CLUSTER_AUTHORIZATION_FAILED:
	// ClusterAction for Fetch, Describe for DescribeQuorum).
	Denied
	// Failing: another error stopped the reading, or the controller does not answer or
	// does not accept the account or the certificate (no right is missing then).
	Failing
	// Closed: Close was called, or the context given to Start ended.
	Closed
)

func (s State) String() string {
	switch s {
	case Starting:
		return "starting"
	case Live:
		return "live"
	case Denied:
		return "denied"
	case Failing:
		return "failing"
	case Closed:
		return "closed"
	}
	return "unknown"
}

// Options of a Reader. The zero value is usable.
type Options struct {
	// Sink receives the changes read, in the order of the log, a fetch at a time
	// (never an empty list). It is called from the goroutine of the reader, before
	// Status says the reader stands at the high watermark again for what it
	// received: a caller that finds CaughtUpAt at or after an instant has been
	// handed every change that was in the log by then. It must not wait long.
	Sink func(changes []Change)
	// Clock is the time of the status; the real one by default.
	Clock clock.Clock
	// Step bounds each request (DescribeQuorum, Fetch), connection included:
	// kafkaclient.StepTimeout by default. A controller that falls silent costs this.
	Step time.Duration
	// MaxWait is how long a controller holds a Fetch that has nothing to return,
	// one second by default; it must be under Step.
	MaxWait time.Duration
	// ErrorRetry is the wait before trying again after an error (5 s), DeniedRetry
	// after a refusal or a failed authentication or TLS handshake (one minute: each
	// try is a refusal that the authorizer of the controller logs, and a failed
	// authentication that counts against the account).
	ErrorRetry, DeniedRetry time.Duration
	// From is where to resume the reading instead of starting at the high watermark: the position that an
	// earlier reader had delivered (Status.Delivered), kept by the caller across a restart. The log is then
	// read from there to its end, and what the controller no longer has (a start of the log that moved past
	// it, an offset or an epoch that the log does not know) is a loss as any other: a Gap, and the reading
	// goes on from the high watermark. FromAt is the instant that position was last known to be up to date
	// (the date of the capture that kept it): the Gap starts there, not at the start of the reader.
	From   *Position
	FromAt time.Time
}

// Position is a place in the log: Offset is the offset of the next record to read, Epoch the epoch of the
// batch just before it (the one a Fetch names as the last it fetched).
type Position struct {
	Offset int64
	Epoch  int32
}

// Status is the state and the diagnosis of the reader.
type Status struct {
	State State
	// Error is the last error of the reading, ErrorAt its time; they are kept
	// once the state is Live again. Errors counts them since the start.
	Error   string
	ErrorAt time.Time
	Errors  uint64
	// Right is the right the controller wants when the state is Denied (RightFetch or
	// RightDescribe): the request that was refused first. The other may be refused too, which
	// the reader finds out once the first is granted. Empty in any other state.
	Right string
	// Gaps counts the losses of data: a stretch of the log that was not read
	// because it was gone when the reader asked for it (the log of the controller
	// starts above the offset the reader stands at). LastGap is the latest, zero
	// before the first: whoever sees Gaps grow reads it there.
	Gaps    uint64
	LastGap Gap

	StartedAt time.Time
	// Next is the offset the reader stands at: every record below it was read
	// (or was there before the start), -1 before the position is known. HW is the
	// high watermark that the last answer gave.
	Next, HW int64
	// Delivered is the position below which every record was handed to the Sink (Offset -1 before the
	// position is known): what a restart resumes from. Next can be ahead of it for the length of a Sink call.
	Delivered Position
	// CaughtUpAt is the last instant at which Next had reached HW, zero before.
	CaughtUpAt time.Time
	// Counts is what the decoder set aside.
	Counts Counts
}

// Gap is a stretch of the log that the reader lost: the controller no longer had
// it when the reader came back for it. The reading resumed at the high watermark
// of that moment, so nothing of the stretch was handed to the Sink.
type Gap struct {
	// From is the last instant at which the reader stood at the high watermark
	// before the loss (its start if it never did), To the instant it resumed. What
	// happened to the cluster between the two is not in the log that was read.
	From, To time.Time
	// FromOffset is the first offset not read, ToOffset the one the reading resumed
	// at: the records in between are lost.
	FromOffset, ToOffset int64
}

// Reader follows __cluster_metadata on a controller of the cluster. Its methods
// are safe for concurrent use.
type Reader struct {
	cl      *kgo.Client
	brokers []*kgo.Broker // the addresses given, in order; only the goroutine of the reader moves cur
	cur     int
	o       Options

	cancel context.CancelFunc
	wg     sync.WaitGroup
	once   sync.Once

	mu        sync.RWMutex
	st        Status
	counts    Counts // written by the goroutine of the reader only, under mu
	lastEpoch int32  // epoch of the last batch read, the one the next Fetch names
	started   bool   // the position is set
	resumed   bool   // the position is the one given in Options.From, and no answer has read from it yet
	answers   uint64 // fetches answered with a high watermark: the proof that the controller in use leads
}

// Start opens a client with opts (the connection options of kafkaclient.Options,
// the addresses of the controllers as bootstrap) and follows the log until Close
// or the end of ctx. It asks the controller where the log stands (DescribeQuorum)
// and reads from the high watermark of that answer, nothing older (or from
// Options.From, when it is given). The
// requests go to the addresses given, and the client sends nothing of its own.
func Start(ctx context.Context, opts []kgo.Opt, o Options) (*Reader, error) {
	if o.Clock == nil {
		o.Clock = clock.Real{}
	}
	if o.Step <= 0 {
		o.Step = kafkaclient.StepTimeout
	}
	if o.MaxWait <= 0 {
		o.MaxWait = time.Second
	}
	if o.ErrorRetry <= 0 {
		o.ErrorRetry = 5 * time.Second
	}
	if o.DeniedRetry <= 0 {
		o.DeniedRetry = time.Minute
	}
	cl, err := kgo.NewClient(clientOpts(opts)...)
	if err != nil {
		return nil, fmt.Errorf("controller client: %w", err)
	}
	seeds := cl.SeedBrokers()
	if len(seeds) == 0 {
		cl.Close()
		return nil, errors.New("controller client: no address")
	}
	r := &Reader{cl: cl, brokers: seeds, o: o}
	r.st = Status{State: Starting, StartedAt: o.Clock.Now(), Next: -1, HW: -1, Delivered: Position{Offset: -1, Epoch: -1}}
	ctx, r.cancel = context.WithCancel(ctx)
	r.wg.Add(1)
	go func() { defer r.wg.Done(); r.run(ctx) }()
	return r, nil
}

// metadataAge is the longest that franz-go accepts for the age of its metadata.
const metadataAge = time.Hour

// clientOpts is opts with what the client of a controller needs. The client is used
// through the brokers it was seeded with, and franz-go still runs its loop of metadata
// refreshes: when it fires (MetadataMaxAge, 5 min) it asks a controller, which does not
// serve Metadata, for one, opens a connection for that (ApiVersions, SASL) and starts
// again every MetadataMinAge (5 s), a connection and an authentication to the next
// controller each time (franz-go 1.22.2, metadata.go, updateMetadataLoop). Both ages at
// the longest franz-go accepts leave it one try an hour.
func clientOpts(opts []kgo.Opt) []kgo.Opt {
	return append(slices.Clone(opts), kgo.MetadataMaxAge(metadataAge), kgo.MetadataMinAge(metadataAge))
}

// Status is the state of the reader.
func (r *Reader) Status() Status {
	r.mu.RLock()
	defer r.mu.RUnlock()
	st := r.st
	st.Counts = r.counts
	st.Counts.Records = slices.Clone(r.counts.Records)
	return st
}

// Close stops the reading and waits for it to end. It is safe to call more than
// once, and it does not wait for a controller: the context of the requests ends
// first.
func (r *Reader) Close() {
	r.once.Do(func() {
		r.cancel()
		r.cl.Close()
	})
	r.wg.Wait()
}

func (r *Reader) run(ctx context.Context) {
	defer r.once.Do(func() { r.cl.Close() }) // the context may have ended without Close
	defer func() {
		r.mu.Lock()
		r.st.State = Closed
		r.mu.Unlock()
	}()
	for {
		err := r.session(ctx)
		if ctx.Err() != nil {
			return
		}
		t := time.NewTimer(r.fail(err))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// fail records an error and tells how long to wait before the next try.
func (r *Reader) fail(err error) time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.st.Errors++
	r.st.Error, r.st.ErrorAt = err.Error(), r.o.Clock.Now()
	var refused *refusal
	if errors.As(err, &refused) {
		r.st.State, r.st.Right = Denied, refused.right
		return r.o.DeniedRetry
	}
	r.st.State, r.st.Right = Failing, ""
	if authFailure(err) {
		return r.o.DeniedRetry // not a missing right, but as little to gain from trying again soon
	}
	return r.o.ErrorRetry
}

// refusal is an error of an authorization, with the right that the request needs.
type refusal struct {
	right string
	err   error
}

func (e *refusal) Error() string { return e.err.Error() }
func (e *refusal) Unwrap() error { return e.err }

// refused marks err as a refusal of the right when the controller says it does not authorize the
// account; any other error is returned as it is.
func refused(err error, right string) error {
	if errors.Is(err, kerr.ClusterAuthorizationFailed) {
		return &refusal{right: right, err: err}
	}
	return err
}

// errNoHW is a controller that answers without a high watermark (-1): a leader
// just elected has not committed anything of its term yet. Nothing can be read
// below a high watermark that is not there, and nothing is wrong either.
var errNoHW = errors.New("the controller has no high watermark yet")

// transportError is a request that got no answer: the connection fell, did not
// open, or the step ran out.
type transportError struct{ err error }

func (e *transportError) Error() string { return e.err.Error() }
func (e *transportError) Unwrap() error { return e.err }

// authFailure tells whether err is the controller refusing the account or the
// certificates, wherever the connection stopped: the SASL answers of franz-go
// (SASL_AUTHENTICATION_FAILED, UNSUPPORTED_SASL_MECHANISM, ILLEGAL_SASL_STATE) and what
// Go says of a TLS handshake that fails (a certificate that no authority signed, an invalid
// one, a wrong host name, a server that does not speak TLS, an alert of the peer). The
// same account fails on every controller: trying again is of no use, and each try
// counts against the account.
func authFailure(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, kerr.SaslAuthenticationFailed) || errors.Is(err, kerr.UnsupportedSaslMechanism) || errors.Is(err, kerr.IllegalSaslState) {
		return true
	}
	var (
		verify    *tls.CertificateVerificationError
		authority x509.UnknownAuthorityError
		invalid   x509.CertificateInvalidError
		host      x509.HostnameError
		header    tls.RecordHeaderError
		alert     tls.AlertError
		op        *net.OpError
	)
	return errors.As(err, &verify) || errors.As(err, &authority) || errors.As(err, &invalid) ||
		errors.As(err, &host) || errors.As(err, &header) || errors.As(err, &alert) ||
		(errors.As(err, &op) && op.Op == "remote error") // an alert after the handshake
}

// moves tells whether err means "ask another address" (NOT_LEADER_OR_FOLLOWER is
// code 6, kerr.NotLeaderForPartition): a connection cut or
// silent, a node that is not the leader, an epoch the leader does not know (or no
// longer knows), a quorum that is electing its leader (BROKER_NOT_AVAILABLE or
// LEADER_NOT_AVAILABLE, seen on 4.4.0 while the leader of the quorum restarts). Whatever else (a refusal, a failed authentication, an unreadable
// batch, a log that diverges) is for the caller to wait on.
func moves(err error) bool {
	if authFailure(err) {
		return false
	}
	var te *transportError
	return errors.As(err, &te) ||
		errors.Is(err, kerr.NotLeaderForPartition) ||
		errors.Is(err, kerr.FencedLeaderEpoch) ||
		errors.Is(err, kerr.UnknownLeaderEpoch) ||
		errors.Is(err, kerr.BrokerNotAvailable) ||
		errors.Is(err, kerr.LeaderNotAvailable)
}

// session follows the log until an error that it cannot get past. A leader that
// changes costs no error: on the answers that say so (see moves) the reader goes
// to the next address, one connection at a time, asks it the epoch (DescribeQuorum)
// and fetches again from the last offset read; after a whole turn of the addresses
// it waits MaxWait and starts another. A controller that says it has no high
// watermark is waited for, MaxWait at a time, on the same address. Both are
// given Step, counted from the last good answer: past it the last error is
// returned (the state becomes Failing) after a whole turn at least.
func (r *Reader) session(ctx context.Context) error {
	var since time.Time // the first trouble since the last good answer
	tried := 0
	for {
		answers := r.answered()
		err := r.follow(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !moves(err) && !errors.Is(err, errNoHW) {
			return err
		}
		if r.answered() != answers || since.IsZero() {
			since, tried = time.Now(), 0
		}
		over := time.Since(since) >= r.o.Step
		if errors.Is(err, errNoHW) {
			if over {
				r.next()
				return err
			}
		} else {
			r.next()
			if tried++; tried < len(r.brokers) {
				continue
			}
			if over {
				return err
			}
			tried = 0
		}
		if !r.pause(ctx, r.o.MaxWait) {
			return ctx.Err()
		}
	}
}

// next moves to the next address of the list.
func (r *Reader) next() { r.cur = (r.cur + 1) % len(r.brokers) }

func (r *Reader) answered() uint64 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.answers
}

// pause waits d; false if the context ended first.
func (r *Reader) pause(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// follow asks the controller of the current address where the quorum stands, then
// fetches until an error. The first time it sets the position at the high
// watermark (or at Options.From); after that the offset and the epoch of the last batch read are kept,
// and only the epoch of the quorum is taken anew.
func (r *Reader) follow(ctx context.Context) error {
	epoch, hw, err := r.quorum(ctx)
	if err != nil {
		return refused(err, RightDescribe)
	}
	if !r.started {
		switch from := r.o.From; {
		case from != nil:
			r.mu.Lock()
			r.st.Next, r.lastEpoch, r.started, r.resumed = from.Offset, from.Epoch, true, true
			r.st.Delivered = *from
			r.mu.Unlock()
		case hw < 0:
			return fmt.Errorf("describe quorum: %w", errNoHW)
		default:
			r.mu.Lock()
			r.st.Next, r.lastEpoch, r.started = hw, epoch, true
			r.st.Delivered = Position{hw, epoch}
			r.mu.Unlock()
		}
	}
	// The log ends before the position, or has not reached the epoch it names (a leader answers INVALID_REQUEST to a
	// Fetch whose last fetched epoch is above its own, bench of the 20 November, 3.9.2 and 4.4.0: fact 7): it is not the
	// log the position was taken in. A leader just elected has no high watermark to say it with: the position is judged
	// at each try while it is not read from yet, not once.
	r.mu.RLock()
	resumed, next, last := r.resumed, r.st.Next, r.lastEpoch
	r.mu.RUnlock()
	if resumed && hw >= 0 && (next > hw || last > epoch) {
		r.lose(next, hw, epoch)
	}
	for ctx.Err() == nil {
		began := time.Now()
		progressed, err := r.fetch(ctx, epoch)
		if err != nil {
			return refused(err, RightFetch)
		}
		// A Fetch that read nothing is not repeated at once, whatever the controller made
		// of MaxWait: an answer that came at once, the id of a snapshot, a batch that the
		// high watermark cuts (it moves in a few tens of ms). A controller that held it
		// for MaxWait has waited already.
		if rest := minFetchGap - time.Since(began); !progressed && rest > 0 && !r.pause(ctx, rest) {
			break
		}
	}
	return ctx.Err()
}

// quorum is DescribeQuorum: the epoch of the leader and the high watermark.
func (r *Reader) quorum(ctx context.Context) (epoch int32, hw int64, err error) {
	return describeQuorum(ctx, r.brokers[r.cur], r.o.Step)
}

// describeQuorum asks a controller where the log stands.
func describeQuorum(ctx context.Context, b *kgo.Broker, step time.Duration) (epoch int32, hw int64, err error) {
	req := kmsg.NewPtrDescribeQuorumRequest()
	rt := kmsg.NewDescribeQuorumRequestTopic()
	rt.Topic = Topic
	rt.Partitions = append(rt.Partitions, kmsg.NewDescribeQuorumRequestTopicPartition())
	req.Topics = append(req.Topics, rt)
	rctx, cancel := context.WithTimeout(ctx, step)
	defer cancel()
	resp, err := b.Request(rctx, req)
	if err != nil {
		return 0, 0, fmt.Errorf("describe quorum: %w", &transportError{err})
	}
	dq := resp.(*kmsg.DescribeQuorumResponse)
	if e := kerr.ErrorForCode(dq.ErrorCode); e != nil {
		return 0, 0, fmt.Errorf("describe quorum: %w", e)
	}
	for _, t := range dq.Topics {
		for _, p := range t.Partitions {
			if e := kerr.ErrorForCode(p.ErrorCode); e != nil {
				return 0, 0, fmt.Errorf("describe quorum: %w", e)
			}
			return p.LeaderEpoch, p.HighWatermark, nil
		}
	}
	return 0, 0, errors.New("describe quorum: no partition in the answer")
}

const maxBytes int32 = 1 << 20

// minFetchGap is the least time between the start of two Fetch when the first read
// nothing.
const minFetchGap = 100 * time.Millisecond

// fetch asks for the records that follow the last one read and takes those that
// are below the high watermark. It tells whether it read any.
func (r *Reader) fetch(ctx context.Context, epoch int32) (progressed bool, err error) {
	r.mu.RLock()
	next, lastEpoch := r.st.Next, r.lastEpoch
	r.mu.RUnlock()

	req := fetchRequest(next, epoch, lastEpoch, r.o.MaxWait, maxBytes)

	rctx, cancel := context.WithTimeout(ctx, r.o.Step)
	defer cancel()
	resp, err := r.brokers[r.cur].Request(rctx, req)
	if err != nil {
		return false, fmt.Errorf("fetch: %w", &transportError{err})
	}
	fr := resp.(*kmsg.FetchResponse)
	if e := kerr.ErrorForCode(fr.ErrorCode); e != nil {
		return false, fmt.Errorf("fetch: %w", e)
	}
	for _, t := range fr.Topics {
		for _, p := range t.Partitions {
			return r.apply(&p, next, epoch)
		}
	}
	return false, errors.New("fetch: no partition in the answer")
}

// fetchRequest asks the log for the records from offset on, as an observer (not a
// replica), naming the epoch of the leader and that of the last record read.
func fetchRequest(offset int64, leaderEpoch, lastEpoch int32, maxWait time.Duration, maxBytes int32) *kmsg.FetchRequest {
	req := kmsg.NewPtrFetchRequest()
	req.ReplicaID = -1
	req.ReplicaState.ID = -1
	req.ReplicaState.Epoch = -1
	req.MaxWaitMillis = int32(maxWait.Milliseconds())
	req.MinBytes = 1
	req.MaxBytes = maxBytes
	req.SessionEpoch = -1
	rt := kmsg.NewFetchRequestTopic()
	rt.Topic, rt.TopicID = Topic, TopicID // the one that the version of the request uses
	rp := kmsg.NewFetchRequestTopicPartition()
	rp.CurrentLeaderEpoch = leaderEpoch
	rp.FetchOffset = offset
	rp.LastFetchedEpoch = lastEpoch // Kafka refuses -1
	rp.LogStartOffset = -1
	rp.PartitionMaxBytes = maxBytes
	rt.Partitions = append(rt.Partitions, rp)
	req.Topics = append(req.Topics, rt)
	return req
}

// apply takes what a partition of a Fetch answers, and tells whether it read records.
func (r *Reader) apply(p *kmsg.FetchResponseTopicPartition, from int64, epoch int32) (bool, error) {
	r.mu.RLock()
	resumed := r.resumed
	r.mu.RUnlock()
	if e := kerr.ErrorForCode(p.ErrorCode); e != nil {
		// A position that the log does not accept is a loss, as long as the reader has not read from it. Without a high
		// watermark to jump to, it is waited for like any other answer without one.
		if errors.Is(e, kerr.InvalidRequest) && resumed {
			if p.HighWatermark < 0 {
				return false, fmt.Errorf("fetch at offset %d: %w (%w)", from, errNoHW, e)
			}
			r.lose(from, p.HighWatermark, epoch)
			return false, nil
		}
		return false, fmt.Errorf("fetch at offset %d: %w", from, e)
	}
	if p.HighWatermark < 0 {
		return false, fmt.Errorf("fetch at offset %d: %w", from, errNoHW)
	}
	// An offset under the start of the log: Kafka answers without an error but with
	// the id of a snapshot (its end is the start of the log) and no batch. The reader
	// resumes at the high watermark.
	if p.SnapshotID.EndOffset >= 0 || p.SnapshotID.Epoch >= 0 {
		r.lose(from, p.HighWatermark, epoch)
		return false, nil
	}
	// The reader reads below the high watermark only, so the log of the controller
	// cannot go back on what it read: a log that says it diverges is not one to follow.
	// The position of Options.From is not something this reader read: a log that does not
	// know it (another cluster at the same address, a log that ends before it) is a loss.
	if div := p.DivergingEpoch; div.Epoch >= 0 || div.EndOffset >= 0 {
		if resumed {
			r.lose(from, p.HighWatermark, epoch)
			return false, nil
		}
		return false, fmt.Errorf("fetch at offset %d: the log diverges (epoch %d ends at %d)", from, div.Epoch, div.EndOffset)
	}
	changes, err := r.decode(p.RecordBatches, p.HighWatermark, from)
	if len(changes) > 0 && r.o.Sink != nil {
		r.o.Sink(changes)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.st.Delivered = Position{r.st.Next, r.lastEpoch} // what the Sink has now is what the position tells
	if err != nil {
		return false, err
	}
	progressed := r.st.Next > from
	r.resumed = false
	r.st.State, r.st.Right, r.st.HW = Live, "", p.HighWatermark
	r.answers++
	if r.st.Next >= p.HighWatermark {
		r.st.CaughtUpAt = r.o.Clock.Now()
	}
	return progressed, nil
}

// lose records a gap: the controller no longer has the offset the reader stands at.
// The reader jumps to hw, which is the only place the log can be read from, and
// takes the epoch of the quorum for the record it has not read, as at the start.
func (r *Reader) lose(from, hw int64, epoch int32) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.o.Clock.Now()
	g := Gap{From: r.st.CaughtUpAt, To: now, FromOffset: from, ToOffset: hw}
	if g.From.IsZero() {
		g.From = r.o.FromAt // a reader that resumed was up to date where the position was kept
	}
	if g.From.IsZero() {
		g.From = r.st.StartedAt
	}
	r.st.Gaps++
	r.st.LastGap = g
	r.st.Next, r.st.HW = hw, hw
	r.st.Delivered = Position{hw, epoch}
	r.lastEpoch = epoch
	r.resumed = false
}

// below picks, in the batches of a Fetch, those that hold something to read and
// end under the high watermark: it skips the ones read already, stops at the first
// one that the answer cuts or that the high watermark cuts, and leaves a batch of
// a length no batch has to Decode, which names the error.
func below(raw []byte, next, hw int64) []byte {
	begin, end := -1, 0
	for p := 0; len(raw)-p >= batchOverhead; {
		length := int(int32(binary.BigEndian.Uint32(raw[p+8:])))
		if length < batchMinLen {
			if begin < 0 {
				begin = p
			}
			return raw[begin:]
		}
		if batchOverhead+length > len(raw)-p {
			break
		}
		first := int64(binary.BigEndian.Uint64(raw[p:]))
		last := first + int64(int32(binary.BigEndian.Uint32(raw[p+23:])))
		if last >= hw {
			break
		}
		if last >= next {
			if begin < 0 {
				begin = p
			}
			end = p + batchOverhead + length
		}
		p += batchOverhead + length
	}
	if begin < 0 {
		return nil
	}
	return raw[begin:end]
}

// decode reads the batches below hw and moves the position past them. The
// changes come back even with an error: they precede the batch that is wrong. The
// lock of Status is held to publish the result, not while the batches are decoded: the
// counts are decoded on a copy, which only this goroutine writes back.
func (r *Reader) decode(raw []byte, hw, from int64) ([]Change, error) {
	b := below(raw, from, hw)
	if len(b) == 0 {
		return nil, nil
	}
	counts := r.counts
	counts.Records = slices.Clone(r.counts.Records)
	var changes []Change
	res, err := Decode(b, &counts, func(c Change) {
		if c.Offset >= from { // a batch that held the start in its middle
			changes = append(changes, c)
		}
	})
	r.mu.Lock()
	r.counts = counts
	if res.Next >= 0 {
		r.st.Next, r.lastEpoch = res.Next, res.Epoch
	}
	r.mu.Unlock()
	if err != nil {
		return changes, fmt.Errorf("fetch at offset %d: %w", from, err)
	}
	return changes, nil
}
