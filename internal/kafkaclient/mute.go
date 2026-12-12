package kafkaclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// A broker that says nothing within the delay of a step costs a cycle that
// delay each time it is asked, and the steps of a cycle ask every broker. A
// cycle (Cycle) therefore keeps a set of the brokers that were silent, and the
// steps that follow leave them out; the next cycle starts with an empty set and
// asks them again. A call made outside a cycle, an action above all (a write, a
// preview, a check), has no set: it behaves as ever, asks every broker and
// sets none aside.

type muteKey struct{}

// muteSet is the brokers set aside during a cycle. It is safe for concurrent
// use.
type muteSet struct {
	mu    sync.Mutex
	aside map[int32]bool
	seeds map[int32]bool // the seeds of the client that said nothing, by their rank: they have no broker ID
	// reached says that a broker known by its ID answered in this cycle: the seeds are no longer asked.
	reached bool
	// quorumDown says that the reading of the quorum has failed in this cycle: the controllers do not answer,
	// and what the brokers hand to them (the reassignments) is not asked.
	quorumDown bool
	// skipped is the brokers that the others say are isolated or gone while they still answer (a stale view): they
	// are asked no more in this cycle, and they are not silent, so Mute does not list them.
	skipped map[int32]bool
	// registry is the DescribeCluster that a broker other than the one that served the metadata gave in this cycle.
	registry *Registry
}

// Cycle gives ctx a new set of silent brokers: the calls made with the context
// it returns set aside the brokers that say nothing and skip them from then on.
func Cycle(ctx context.Context) context.Context {
	return CycleWithout(ctx, nil)
}

// CycleWithout is Cycle with the brokers aside already set aside: a request made outside the cycle that set them aside (the
// guard of the cluster id, which the loops of collection ask when they have read) does not go to a broker that said nothing
// in the last cycles, and it is made the way a step of a cycle is, one broker after the other.
func CycleWithout(ctx context.Context, aside []int32) context.Context {
	s := &muteSet{aside: make(map[int32]bool, len(aside)), seeds: map[int32]bool{}}
	for _, id := range aside {
		s.aside[id] = true
	}
	return context.WithValue(ctx, muteKey{}, s)
}

// InCycleOf gives ctx the set of silent brokers of the cycle: what is asked with it leaves out the brokers that the cycle set
// aside, and sets aside those that say nothing in their turn, for the cycle too. ctx is returned as it is when cycle has no
// set. Only the set is taken from cycle, not its end: the request that the cycle makes after its reading keeps its own.
func InCycleOf(ctx, cycle context.Context) context.Context {
	s := muteOf(cycle)
	if s == nil {
		return ctx
	}
	return context.WithValue(ctx, muteKey{}, s)
}

// Mute gives, sorted, the brokers set aside in the cycle of ctx; nil outside a
// cycle.
func Mute(ctx context.Context) []int32 {
	s := muteOf(ctx)
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []int32
	for id := range s.aside {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

func muteOf(ctx context.Context) *muteSet {
	s, _ := ctx.Value(muteKey{}).(*muteSet)
	return s
}

func (s *muteSet) reach() {
	s.mu.Lock()
	s.reached = true
	s.mu.Unlock()
}

// seedsLeftOut says that a broker known by its ID has answered in the cycle: the brokers it knows are there, and a step that
// fails goes to the next of them, not to seeds that may be those that are silent.
func (s *muteSet) seedsLeftOut() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reached
}

func (s *muteSet) skip(id int32) {
	s.mu.Lock()
	if s.skipped == nil {
		s.skipped = map[int32]bool{}
	}
	s.skipped[id] = true
	s.mu.Unlock()
}

func (s *muteSet) isSkipped(id int32) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.skipped[id]
}

func (s *muteSet) setQuorumDown() {
	s.mu.Lock()
	s.quorumDown = true
	s.mu.Unlock()
}

func (s *muteSet) isQuorumDown() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.quorumDown
}

func (s *muteSet) seedMuted(id int32) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seeds[id]
}

// setSeedAside leaves a seed out of the steps that follow when it said nothing.
func (s *muteSet) setSeedAside(id int32, err error) {
	if silent(err) {
		s.mu.Lock()
		s.seeds[id] = true
		s.mu.Unlock()
	}
}

func (s *muteSet) muted(id int32) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.aside[id]
}

// brokerIDs is the brokers of the last metadata read: franz-go gives no ID for
// the brokers it has discovered, so the steps of a cycle take them from here.
type brokerIDs struct {
	mu    sync.Mutex
	ids   []int32
	metas []BrokerMeta
}

// set keeps the brokers of a metadata answer and says whether they differ from
// those of the previous one (IDs, hosts, ports).
func (b *brokerIDs) set(metas []BrokerMeta) (changed bool) {
	ids := make([]int32, len(metas))
	for i, m := range metas {
		ids[i] = m.ID
		m.Rack = ""
		metas[i] = m
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	changed = !slices.Equal(b.metas, metas)
	b.ids, b.metas = ids, metas
	return changed
}

func (b *brokerIDs) get() []int32 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.ids
}

// ErrAside is what a step says of a broker it does not ask.
var ErrAside = errors.New("silent in this cycle, set aside")

// silent says whether err is a broker that did not answer: a delay that ran out,
// a connection that was not made. A refusal of a right, or any other error that
// Kafka gives, is an answer.
func silent(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) {
		return true
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	var oe *net.OpError
	return errors.As(err, &oe) && oe.Op == "dial"
}

// setAside notes that broker id gave err in a step of the cycle of ctx, which is
// the context of the cycle, not that of the step: a cycle that ends, or is
// cancelled, makes every broker late.
func setAside(ctx context.Context, id int32, err error) {
	if s := muteOf(ctx); s != nil && id >= 0 && ctx.Err() == nil && silent(err) {
		s.mu.Lock()
		s.aside[id] = true
		s.mu.Unlock()
	}
}

// setAsideShards does it for the shards of a request that went to several
// brokers.
func setAsideShards(ctx context.Context, shards []kgo.ResponseShard) {
	for _, sh := range shards {
		if sh.Err != nil {
			setAside(ctx, sh.Meta.NodeID, sh.Err)
		}
	}
}

// roster gives the brokers a step asks in the cycle of ctx and those it leaves
// out, sorted. ok is false outside a cycle, or when no metadata has been read
// yet: the step then goes as it does outside a cycle.
func (c *Client) roster(ctx context.Context) (live, aside []int32, ok bool) {
	s := muteOf(ctx)
	if s == nil {
		return nil, nil, false
	}
	ids := c.known.get()
	for _, id := range ids {
		if s.muted(id) {
			aside = append(aside, id)
		} else {
			live = append(live, id)
		}
	}
	return live, aside, len(ids) > 0
}

// asideErrs says, for each broker a step leaves out, that it does.
func asideErrs(aside []int32) []error {
	out := make([]error, len(aside))
	for i, id := range aside {
		out[i] = fmt.Errorf("broker %d: %w", id, ErrAside)
	}
	return out
}

// atBrokers sends the request that mk builds for each of the brokers to it, all
// at once, within one step, and gives an answer for each, as RequestSharded does
// for all of them; the brokers that say nothing are set aside.
func (c *Client) atBrokers(ctx context.Context, ids []int32, mk func(id int32) kmsg.Request) []kgo.ResponseShard {
	sctx, cancel := withStep(ctx)
	defer cancel()
	out := make([]kgo.ResponseShard, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Go(func() {
			req := mk(id)
			resp, err := c.cl.Broker(int(id)).RetriableRequest(sctx, req)
			out[i] = kgo.ResponseShard{Meta: kgo.BrokerMetadata{NodeID: id}, Req: req, Resp: resp, Err: err}
			setAside(ctx, id, err)
		})
	}
	wg.Wait()
	return out
}

// MetadataChecked is Metadata with a second opinion, in a cycle: an isolated broker (cut from the controllers
// but still reached by its clients) answers the metadata from a view that is no longer fresh, in which it still
// stands, and the broker that is asked first, the one of the lowest ID, would give that view for the cluster's.
// The brokers that the metadata lists are therefore asked, of a broker other than the one that answered, what
// DescribeCluster lists (Registry); if it does not count the first as registered and not fenced, that broker is
// left out for the rest of the cycle and the metadata is read again from another. The registry that was read is
// kept for the cycle (CycleRegistry). With one broker only, or outside a cycle, it is Metadata.
func (c *Client) MetadataChecked(ctx context.Context) (Metadata, error) {
	md, from, err := c.metadata(ctx)
	s := muteOf(ctx)
	if err != nil || s == nil || from == noBroker || len(md.Brokers) < 2 {
		return md, err
	}
	reg, rerr := c.registry(ctx, from)
	if rerr != nil {
		return md, nil // no second opinion: the first stands, as it did
	}
	s.mu.Lock()
	s.registry = &reg
	s.mu.Unlock()
	if reg.Alive(from) {
		return md, nil
	}
	s.skip(from)
	if again, _, err := c.metadata(ctx); err == nil {
		return again, nil
	}
	return md, nil
}

// CycleRegistry gives the registry that MetadataChecked read in the cycle of ctx, if it did.
func CycleRegistry(ctx context.Context) (Registry, bool) {
	s := muteOf(ctx)
	if s == nil {
		return Registry{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.registry == nil {
		return Registry{}, false
	}
	return *s.registry, true
}

// ErrQuorumDown is what a step that depends on the controllers says when the reading of the quorum has
// just failed in the cycle: it is not asked.
var ErrQuorumDown = errors.New("skipped: the quorum of the metadata does not answer")

// ErrQuorumHeld is what the reading of the quorum says when it was sent on an established connection to every
// broker that was asked and each of them held it past the delay: the controllers do not answer. It is the only
// failure that says the quorum does not answer.
var ErrQuorumHeld = errors.New("the quorum holds the request")

// ErrQuorumUnread is what the reading of the quorum says of any other failure (a connection that is not made, a
// handshake or an authentication that is refused, a broker out of reach, an error answered): the quorum was
// not read, which says nothing of it.
var ErrQuorumUnread = errors.New("the quorum was not read")

// ErrNoBroker is what ask says when, in a cycle, every broker is set aside and there is no seed
// left to ask: the steps of the cycle have not been tried at all.
var ErrNoBroker = errors.New("no broker left to ask: all are silent")

// InCycle says whether ctx is that of a cycle of the collector (Cycle), not that of an action.
func InCycle(ctx context.Context) bool { return muteOf(ctx) != nil }

// quorumStep is the delay of the requests that a broker hands to the controllers (the quorum, the
// reassignments), shorter than a step: Kafka does not answer them at all when the quorum has lost its
// majority (a broker holds them 30 s and more), and a broker that holds them is not a broker that is silent.
// One broker after the other gets it, quorumTries of them at most, so a cycle in which the quorum does not
// answer lasts three times that delay (9 s) whatever the size of the cluster, and the collection waits three
// times as long again before the next one: the delay is short for the loss to be told in good time
// (quorumLostFor).
const quorumStep = 3 * time.Second

// quorumTries is how many brokers are asked for a request that goes to the controllers before the cycle
// gives it up: they all hold it the same way when the quorum is lost.
const quorumTries = 3

// toController says that a broker hands the request to the controllers: it answers only when they do.
func toController(req kmsg.Request) bool {
	switch req.(type) {
	case quorumRequest, *kmsg.DescribeQuorumRequest, *kmsg.ListPartitionReassignmentsRequest:
		return true
	}
	return false
}

// quorumRequest is the request for the quorum, which a broker holds when the controllers have lost their
// majority. A broker handles the requests of a connection one after the other, so a request that it holds
// delays all those sent behind it on the same connection (the offsets and the groups of the other loops
// waited 10 to 15 s behind it at the bench, and a delay of a step then makes the broker "silent"). franz-go
// sends the requests that carry a timeout (kmsg.TimeoutRequest) on a connection of their own: this one
// says it has one, 0 (kgo adds its own margin to it), and gets that connection, as the request for the
// reassignments, which carries a real one, already has.
type quorumRequest struct{ *kmsg.DescribeQuorumRequest }

func (quorumRequest) Timeout() int32 { return 0 }

// quorumDelay gives the delay of the request for the quorum (Client.quorumWait, for the tests).
func (c *Client) quorumDelay() time.Duration {
	if c.quorumWait > 0 {
		return c.quorumWait
	}
	return quorumStep
}

// ask sends req to any broker and gives the answer, within the delay of a step
// when step is true. In a cycle, the brokers are asked one after the other,
// those of the last metadata in the order of their IDs and without those set
// aside, then, until a broker has answered in the cycle, the seeds of the client,
// which have no ID to be set aside by (a seed that said nothing is left out for
// the rest of the cycle): the brokers of the last metadata are asked by ID, and a
// client that has lost them, or whose brokers came back at another address, finds
// them again only by its seeds, as it does at its start. Each
// is given the delay of a step, and one that does not answer is set aside and
// followed by the next.
func (c *Client) ask(ctx context.Context, req kmsg.Request, step bool) (kmsg.Response, error) {
	resp, _, err := c.askFrom(ctx, req, step, noBroker)
	return resp, err
}

// noBroker is the id that stands for no broker (askFrom: none left out; its answer: not a broker known by its id).
const noBroker int32 = -1

// askFrom is ask that says which broker answered (noBroker when it was not one known by its ID: a seed, or, outside a
// cycle, any request but the metadata, which the client sends to a broker of its choice), and leaves except out of
// the brokers it goes to, in a cycle or out of one (a second opinion is asked of a broker other than the one that
// gave the first).
func (c *Client) askFrom(ctx context.Context, req kmsg.Request, step bool, except int32) (kmsg.Response, int32, error) {
	s := muteOf(ctx)
	if s == nil {
		if except != noBroker {
			// Outside a cycle too, a second opinion goes to a broker other than the first: the ones known by
			// their ID, one after the other, none set aside (there is no set).
			return c.askOthers(ctx, req, step, except)
		}
		if step {
			var cancel context.CancelFunc
			ctx, cancel = withStep(ctx)
			defer cancel()
		}
		if _, ok := req.(*kmsg.MetadataRequest); ok {
			// The metadata goes to one broker, and a second opinion needs to know which: the shard says it
			// (a seed has no ID of its own: its node is negative).
			shards := c.cl.RequestSharded(ctx, req)
			if len(shards) != 1 {
				return nil, noBroker, fmt.Errorf("metadata: %d answers", len(shards))
			}
			from := noBroker
			if id := shards[0].Meta.NodeID; id >= 0 {
				from = id
			}
			return shards[0].Resp, from, shards[0].Err
		}
		resp, err := c.cl.Request(ctx, req)
		return resp, noBroker, err
	}
	quorum := toController(req)
	type target struct {
		id   int32
		seed bool
		b    *kgo.Broker
	}
	var targets []target
	for _, id := range c.known.get() {
		if !s.muted(id) && !s.isSkipped(id) && id != except {
			targets = append(targets, target{id, false, c.cl.Broker(int(id))})
		}
	}
	if !s.seedsLeftOut() {
		for i, b := range c.cl.SeedBrokers() {
			if !s.seedMuted(int32(i)) {
				targets = append(targets, target{int32(i), true, b})
			}
		}
	}
	if len(targets) == 0 {
		return nil, noBroker, ErrNoBroker
	}
	if quorum && len(targets) > quorumTries {
		targets = targets[:quorumTries]
	}
	var last error
	held := true // every attempt reached a connection and was held there
	for i, t := range targets {
		sctx, cancel := withStep(ctx)
		if quorum {
			cancel()
			sctx, cancel = context.WithTimeout(ctx, c.quorumDelay())
		}
		final := i == len(targets)-1 // no other broker to go to
		var resp kmsg.Response
		var err error
		if quorum {
			var sent bool
			resp, sent, err = c.toController(sctx, t.b, req, final)
			if err != nil && (!sent || !silent(err)) {
				held = false
			}
		} else if final {
			resp, err = t.b.RetriableRequest(sctx, req)
		} else {
			resp, err = t.b.Request(sctx, req)
		}
		cancel()
		if err == nil {
			from := noBroker
			if !t.seed {
				s.reach()
				from = t.id
			}
			return resp, from, nil
		}
		if ctx.Err() != nil || tooOld(err) || errors.Is(err, kerr.UnsupportedVersion) {
			return nil, noBroker, err
		}
		// A broker that holds the request for the quorum is not silent: it asks a controller that
		// does not answer, and answers the other requests.
		if !quorum {
			if t.seed {
				s.setSeedAside(t.id, err)
			} else {
				setAside(ctx, t.id, err)
			}
		}
		last = err
	}
	if quorum {
		// Only a request that was written to an established connection and held there by every broker
		// asked tells that the controllers do not answer. A connection that was not made, a handshake or
		// an authentication refused, a broker out of reach: the controllers were not asked.
		if held {
			return nil, noBroker, fmt.Errorf("%w: %w", ErrQuorumHeld, last)
		}
		return nil, noBroker, fmt.Errorf("%w: %w", ErrQuorumUnread, last)
	}
	return nil, noBroker, last
}

// askOthers is askFrom outside a cycle with a broker to leave out: the brokers known by their ID, in order of ID, are
// asked one after the other until one answers; ErrNoBroker when none is known but except.
func (c *Client) askOthers(ctx context.Context, req kmsg.Request, step bool, except int32) (kmsg.Response, int32, error) {
	last := ErrNoBroker
	for _, id := range c.known.get() {
		if id == except {
			continue
		}
		resp, err := c.askBroker(ctx, id, req, step)
		if err == nil {
			return resp, id, nil
		}
		if ctx.Err() != nil {
			return nil, noBroker, err
		}
		last = err
	}
	return nil, noBroker, last
}

// askBroker sends req to the broker id, and to no other, within the delay of a step when step is true. In a cycle, a
// broker that says nothing is set aside, as a step does with those it asks.
func (c *Client) askBroker(ctx context.Context, id int32, req kmsg.Request, step bool) (kmsg.Response, error) {
	sctx := ctx
	if step {
		var cancel context.CancelFunc
		sctx, cancel = withStep(ctx)
		defer cancel()
	}
	resp, err := c.cl.Broker(int(id)).Request(sctx, req)
	if err != nil {
		setAside(ctx, id, err) // the context of the cycle, not that of the step
	}
	return resp, err
}

// toController sends to broker b a request that it hands to the controllers, within the delay of ctx, and says
// whether it was written to a connection (sent): a request that was, and that got no answer in time, was
// held. The request for the quorum goes on a connection of its own; when that one cannot be opened (a
// handshake refused while the established connections hold, as when a certificate expires in operation),
// it goes on the ordinary connection, with the same delay, which the first try has not used up when it was
// refused at once.
func (c *Client) toController(ctx context.Context, b *kgo.Broker, req kmsg.Request, final bool) (resp kmsg.Response, sent bool, err error) {
	send := func(r kmsg.Request) (kmsg.Response, bool, error) {
		before := c.meter.sentToControllers()
		var resp kmsg.Response
		var err error
		if final {
			resp, err = b.RetriableRequest(ctx, r)
		} else {
			resp, err = b.Request(ctx, r)
		}
		return resp, c.meter.sentToControllers() > before, err
	}
	resp, sent, err = send(req)
	if qr, ok := req.(quorumRequest); ok && err != nil && !sent && ctx.Err() == nil {
		resp, sent, err = send(qr.DescribeQuorumRequest)
	}
	return resp, sent, err
}
