package collector

import (
	"context"
	"errors"
	"fmt"
	"time"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// The cluster the history keeps is told apart from the one at the address by its id. The address moves from one
// cluster to another at one instant, for every client of Koncierge: what a cycle read before an answer "the id is the
// one the history keeps" that it got after the reading comes from the first cluster. The rule, the same for every
// cycle that reads Kafka (topology, offsets, ACLs, features, commits of the stream) or the machines of the cluster
// (agents of the brokers and of the hosts, certificates): nothing a cycle has read is kept (served from memory, put in a
// buffer, remembered from one cycle to the next, written) before the id has been confirmed after the reading, and unless
// no transition of the state below happened since the cycle began. The writes of the history themselves are held back
// by its suspension (store.History.Suspend) while the state lasts, which is why no cycle tests the state before a write.
//
// The generation counts the transitions: it is raised when the state is entered and when it is left, in the same
// critical section that changes the state. A cycle takes it (begin) before it reads anything from the address or the
// machines, and gives it to the verdict, which refuses when it is not the current one: a cycle whose reading crossed the
// whole state (the address answered for the other cluster and for the first again before the confirmation of the id,
// which then says "the same") has read at least partly the other cluster, and would be admitted by the id alone.

// ClusterChange is the state of a cluster whose address answers for another cluster id than the one the
// history keeps since the first contact: a cluster replaced, or an address that moved. The collector reads
// but writes nothing of it, and serves the last reading of the first cluster, stale, as for a cluster that
// does not answer. The state ends when the kept id answers again.
type ClusterChange struct {
	// Expected is the id the history keeps, Received the one the last reading carried.
	Expected string `json:"expected"`
	Received string `json:"received"`
	// Since is the date (ms) at which another id was first received: when the answer came, not when the cycle
	// that asked began (a cycle may wait out the reconnection of its client, and begin before the other cluster answers).
	Since int64 `json:"since"`
}

// ClusterChange gives the state of the cluster change, nil when the id answers as the history keeps it.
// The value is never written again once given.
func (c *Cluster) ClusterChange() *ClusterChange {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.health.ClusterChanged
}

// clusterChanged says whether the collector is in the state of the cluster change. The cycles do not use it to begin
// (they take begin, which says it with the generation, under one lock); the readings that keep nothing do.
func (c *Cluster) clusterChanged() bool { return c.ClusterChange() != nil }

// A Forgetful source can forget what it kept of its readings (source.Kafka). The collector asks it at both ends of the
// state of the cluster change, and never on a refusal that leaves the state as it is.
type Forgetful interface {
	Forget()
}

// A SeedAsker source can read the id of the cluster at the seed addresses of its configuration (source.Kafka): the ids that
// answered, distinct and none empty, an empty list when none did, within a short budget of its own. The client of the source
// keeps to the brokers it knows by their ID, so that an address that moves to another cluster while the first lives is seen
// by this and not by ClusterID. A source that has none (the simulator) leaves the guard to ClusterID alone.
type SeedAsker interface {
	SeedClusterIDs(ctx context.Context) []string
}

// idBudget bounds the request for the id that admit makes.
const idBudget = 30 * time.Second

// begin is what a cycle does before it reads anything from the address or the machines: it takes the generation, and
// says whether the state of the cluster change stands (then the cycle reads nothing). Both are read together, under one
// lock, as the transitions change them.
func (c *Cluster) begin() (gen uint64, changed bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.gen, c.health.ClusterChanged != nil
}

// lastSame is the instant of the last verdict "the id is the one the history keeps" (the start before any).
func (c *Cluster) lastSame() time.Time {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.sameAt
}

// genIs says that no transition happened since gen was taken.
func (c *Cluster) genIs(gen uint64) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.gen == gen
}

// current says that no transition happened since gen was taken and that the state does not stand.
func (c *Cluster) current(gen uint64) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.gen == gen && c.health.ClusterChanged == nil
}

// admit says whether a cycle that has read Kafka may keep what it read: it reads the id of the cluster, always, by a
// request for the metadata of no topic made after the reading, and compares it with the one the history keeps. gen is the
// generation the cycle took before it began to read (begin); one that has changed since refuses, whatever the id says.
//
//   - the same id admits;
//   - another id refuses and raises the state (the history is suspended, see enterChange);
//   - a request that fails refuses and leaves the state as it is: why says it, and is what the health of the cycle
//     shows;
//   - an id that is not given says nothing, as the frame says of an empty id: the verdict follows the state, admitted
//     outside the state of the cluster change, refused during it, and nothing changes;
//   - no id kept yet (first contact, a base that is empty) admits without asking anything.
//
// Every admission is decided after the last thing that takes time (the request for the id), by the generation.
//
// The source forgets what it kept (forgetSource) on the entry into the state and on the exit from it, never on a refusal
// that leaves the state as it is: by the model, a later verdict "the same" means that those readings were the first
// cluster's, and a later verdict "another" has them forgotten; a passing failure must not make a cluster of 25 000
// topics read all its configurations again.
func (c *Cluster) admit(ctx context.Context, gen uint64) (ok bool, why string) {
	return c.verdict(ctx, gen, "", false, nil)
}

// admitReading is admit for what is read of the machines of the cluster and not from Kafka: the agents of the brokers and
// of the hosts, and the certificates. The rule is the same (nothing is kept before the id is confirmed after the reading),
// with one difference, wanted: an id that cannot be read admits. These readings are what a Kafka that does not answer must
// not take away: the metrics of the hosts say why it is mute, and a certificate that has expired is what makes it so. Every
// other verdict is admit's: the same id, or no id to tell by, admits; another id refuses, raises the state and has the
// source forget; an id that is not given says nothing and the verdict follows the state, so that during the state nothing is
// admitted (and these readings are not even made, see their cycles).
func (c *Cluster) admitReading(ctx context.Context, gen uint64) bool {
	ok, _ := c.verdict(ctx, gen, "", true, nil)
	return ok
}

// admitTopology is admit for the topology cycle: the id its own answer carries is compared too, for the address may
// have moved back between the reading and the request that follows it. An answer that carries none says nothing. It is also
// the one cycle that reads the id at the seed addresses (askSeeds, begun with the cycle): the client may be on the first
// cluster by the brokers it knows while the address answers for another.
func (c *Cluster) admitTopology(ctx context.Context, gen uint64, topo *source.Topology, seeds seedRead) (ok bool, why string) {
	return c.verdict(ctx, gen, topo.ClusterID, false, seeds)
}

// seedRead is the reading of the id at the seed addresses, made while the cycle reads: a seed that does not answer costs
// its budget, which the reading of the cycle (a broker that is silent costs a step) hides, and the cycle is never held by
// it longer than that. What the cycle reads comes from the brokers of the client whatever the seeds say, so that the moment
// of their answer within the cycle changes nothing to what is admitted.
type seedRead chan []string

// askSeeds begins the reading of the id at the seed addresses (SeedAsker): a source that cannot says no id.
func (c *Cluster) askSeeds(ctx context.Context) seedRead {
	r := make(seedRead, 1)
	s, ok := c.src.(SeedAsker)
	if !ok {
		r <- nil
		return r
	}
	go func() { r <- s.SeedClusterIDs(ctx) }()
	return r
}

// otherAtSeeds waits for the reading of the seeds and gives an id that is not the one the history keeps, "" when they all
// give it, when none answers (a seed in default says nothing: it neither raises the state nor keeps it) or when there is
// no reading. It is read once.
func otherAtSeeds(r seedRead, kept string) string {
	if r == nil {
		return ""
	}
	for _, id := range <-r {
		if id != "" && id != kept {
			return id
		}
	}
	return ""
}

// askID reads the id of the cluster at the address, within idBudget. The request leaves out the brokers that said nothing:
// those of the cycle that has just read when ctx carries its set (the topology cycle gives it, the offsets cycle is that
// context), those that the last topology and the last offsets cycles set aside when the guard is asked by a loop outside any
// cycle. A broker that is asked for it, and says nothing, costs a step more (15 s) to a request that is then refused. While
// the state of the cluster change lasts, none is left out: the last topology is the first cluster's, and the numbers of its
// brokers that were set aside may be those of brokers of the other cluster, that answer.
func (c *Cluster) askID(ctx context.Context) (string, error) {
	if !kafkaclient.InCycle(ctx) && !c.clusterChanged() {
		c.mu.RLock()
		aside := c.silent(c.latest.Topology)
		c.mu.RUnlock()
		ctx = kafkaclient.CycleWithout(ctx, aside)
	}
	ask, cancel := context.WithTimeout(ctx, idBudget)
	defer cancel()
	return c.src.ClusterID(ask)
}

// answered notes that the guard has had a verdict that tells something: an answer of the address, or no id kept to compare
// it with.
func (c *Cluster) answered() {
	c.mu.Lock()
	c.idAsked = true
	c.mu.Unlock()
}

// AwaitingVerdict says that the collector has not yet had the first verdict of the guard, and that the history keeps an id:
// since the start nothing has said whether the address answers for the cluster of the history, so nothing may be written
// to it (the jobs of moves and of replays wait, the routes that write answer as for a cluster not read yet). It ends at
// the first answer of the address, whichever it is (the same id, another, none), and never begins again. Without an id
// kept (first contact), nothing waits: the first capture will define it. An id kept that cannot be read waits.
func (c *Cluster) AwaitingVerdict(ctx context.Context) bool {
	if c.hist == nil {
		return false
	}
	c.mu.RLock()
	asked := c.idAsked
	c.mu.RUnlock()
	if asked {
		return false
	}
	kept, err := c.hist.KafkaID(ctx)
	return err != nil || kept != ""
}

// keptID reads the id the history keeps; why is the reason of a failure.
func (c *Cluster) keptID(ctx context.Context) (kept, why string) {
	kept, err := c.hist.KafkaID(ctx)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			c.log.Error("the cluster id kept by the history is unreadable", "err", err)
		}
		return "", "cluster id: the one the history keeps is unreadable: " + err.Error()
	}
	return kept, ""
}

// verdict is admit. seen is the id the reading itself carried ("" when it carries none), at the date of the reading (ms).
// With unreadable, a request for the id that fails admits (admitReading) instead of refusing. With seeds (the topology
// cycle only), the id at the seed addresses is read too when the others say nothing against the cluster, and another one
// there is another id, as the client's would be. The generation is checked before the request (nothing is asked for a
// reading that is lost) and again at every admission, after it: the request takes time, and a transition may come in it.
func (c *Cluster) verdict(ctx context.Context, gen uint64, seen string, unreadable bool, seeds seedRead) (ok bool, why string) {
	if c.hist == nil {
		return true, ""
	}
	if !c.current(gen) {
		// A transition came while this cycle was in flight, or the state stands: what it read is not the first cluster's, or
		// cannot be told.
		return false, ""
	}
	kept, why := c.keptID(ctx)
	if why != "" {
		return false, why
	}
	if kept == "" { // nothing kept yet: nothing to tell them apart by
		c.answered()
		return c.current(gen), ""
	}
	got := seen
	if got == "" || got == kept { // the answer says nothing, or says it is the cluster: the request has the last word
		var err error
		if got, err = c.askID(ctx); err != nil {
			if unreadable {
				return c.current(gen), ""
			}
			return false, "cluster id: " + err.Error()
		}
	}
	if got == "" || got == kept { // the client is where the history is, or says nothing: the address may not be
		if other := otherAtSeeds(seeds, kept); other != "" {
			got = other
		}
	}
	switch got {
	case "": // an id that is not given says nothing: the state is not the one of the change, so the cycle goes on
		c.answered()
		return c.current(gen), ""
	case kept:
		c.answered()
		ok = c.current(gen)
		if ok {
			c.mu.Lock()
			c.sameAt = c.clk.Now()
			c.mu.Unlock()
		}
		return ok, ""
	}
	c.enterChange(ctx, kept, got)
	c.forgetSource()
	return false, ""
}

// topologyDuringChange is the topology cycle while the state of the cluster change lasts: it reads nothing of the cluster
// but its id, so that nothing of the other one is read, kept or asked again (a topology of 25 000 topics is a reading of
// all their configurations). Another id keeps the state, and the id received follows; an id that cannot be read, or that
// is not given, keeps it; the id the history keeps ends it (leaveChange), and the cycle goes on as the start of the
// collection does: the features, then the topology, whose reading is admitted by the usual way. The caller holds topoMu.
// It says whether the cycle goes on with its reading.
func (c *Cluster) topologyDuringChange(ctx context.Context, start time.Time) (goOn bool) {
	refuse := func(why string) bool {
		if !errors.Is(ctx.Err(), context.Canceled) {
			c.noteRefused(start.UnixMilli(), c.clk.Now().Sub(start).Milliseconds(), why)
		}
		return false
	}
	seeds := c.askSeeds(ctx) // with the request for the id
	kept, why := c.keptID(ctx)
	if why != "" {
		return refuse(why)
	}
	if kept != "" {
		got, err := c.askID(ctx)
		switch {
		case err != nil:
			return refuse("cluster id: " + err.Error())
		case got == "":
			return refuse("cluster id: the cluster gave none")
		case got != kept:
			c.enterChange(ctx, kept, got)
			return refuse("")
		}
		// The client is back on the cluster of the history: the address must be too, for it to end the state.
		if other := otherAtSeeds(seeds, kept); other != "" {
			c.enterChange(ctx, kept, other)
			return refuse("")
		}
	}
	c.leaveChange(ctx)
	c.CollectFeatures(ctx)
	return true
}

// forgetSource has the source forget what it kept of its readings, and has the features read again.
func (c *Cluster) forgetSource() {
	if f, ok := c.src.(Forgetful); ok {
		f.Forget()
	}
	c.featuresRead.Store(false)
}

// The transitions of the state of the cluster change are these two functions, and nothing else changes it. They
// are one at a time (transMu), and an entry that has not ended holds back the exit that follows it.
//
// What a transition leaves alone, on purpose: the traces that only admitted readings have fed (the buffers and the
// end marks, the lags, the rewinds, the positions past the end, the state of the groups that rebal follows, what the
// mute brokers were): they are the first cluster's own, and a return is a stop of the collection of the cluster, as
// when it does not answer for a while. The agents and the certificates are those of B8c.

// enterChange raises the state of the cluster change: the id that the history keeps is expected, got is the one the
// address now answers with; the state is dated at the clock of the collector when it is raised. Raised first, so that nothing more is kept (the cycles that
// are in flight find it at their admit), then the buffers are written (they hold points that were admitted, of the
// first cluster), the history is suspended, and the readers that read the address by themselves are stopped (the
// stream of __consumer_offsets, the log of the metadata): they read the other cluster now. The source is told to
// forget by the refusal that follows. A state that already stands keeps its date and takes the id now received.
func (c *Cluster) enterChange(ctx context.Context, kept, got string) {
	c.transMu.Lock()
	defer c.transMu.Unlock()
	c.mu.Lock()
	cur := c.health.ClusterChanged
	if cur != nil {
		if cur.Received != got {
			c.health.ClusterChanged = &ClusterChange{Expected: kept, Received: got, Since: cur.Since}
		}
		c.mu.Unlock()
		return
	}
	c.gen++
	c.idAsked = true
	c.health.ClusterChanged = &ClusterChange{Expected: kept, Received: got, Since: c.clk.Now().UnixMilli()}
	c.mu.Unlock()
	c.log.Warn("the cluster answers for another id than the history keeps: the history is suspended", "expected", kept, "received", got)
	// Written before the suspension, and with no lock that the API takes held: Suspend waits for a write in progress,
	// a compaction included.
	c.flush(context.WithoutCancel(ctx))
	c.hist.Suspend()
	c.stopStream()
	c.stopMetaLog()
	// What the connections noted of the other cluster before this verdict (the handshake that showed its id notes its
	// certificate first) is forgotten: the entries of the addresses of the cluster noted after the last verdict "the same".
	// What was noted before stays served, like the rest of the last reading of the first cluster (stale). Accepted: a
	// handshake of the second cluster that replaced the entry of a broker of the first leaves that broker with no
	// certificate served while the state lasts (an absence is better than a certificate that is not its own), and so does one
	// of the first renewed just before the change. The exit reads everything again. Nothing is read, nor noted, meanwhile.
	c.certs.dropSince(c.lastSame())
}

// leaveChange ends the state of the cluster change: the kept id answers again. Everything that holds a trace of
// the readings made while the address answered for another cluster starts over as at the start of the collection:
// the source forgets, the stream and the log of the metadata are opened again (an injected stream is neither closed
// nor opened: it is its owner's, it has no way to forget, and what the collector remembers of it starts over except
// its two cursors), the boundary of the commits is a first one, the ACLs read next are a reference that tells
// nothing, the features are read again, the agents have no previous reading to take a rate from, and the certificates of
// the addresses of the cluster are read again (a full reading is asked once the state is lowered). Then the history is
// resumed (its next line stored tells the stop of the collection, whatever the delay), and only then the state is lowered, so that no cycle keeps anything before the end of it. The caller is the
// topology cycle: it holds topoMu.
func (c *Cluster) leaveChange(ctx context.Context) {
	c.transMu.Lock()
	defer c.transMu.Unlock()
	c.mu.RLock()
	cur := c.health.ClusterChanged
	metaCtx := c.metaCtx
	c.mu.RUnlock()
	if cur == nil {
		return
	}
	c.forgetSource()
	c.stopStream() // one that a capture in flight opened meanwhile
	if c.streamCtx != nil || c.injected != nil {
		c.beginStream(c.streamCtx)
	}
	if metaCtx != nil {
		c.metaTrail = metaTrail{}
		c.startMetaLog(metaCtx)
	}
	c.commitsMu.Lock()
	c.commitTrack = commitTrack{}
	c.commitsMu.Unlock()
	c.acl.mu.Lock()
	c.acl.held, c.acl.at = nil, 0
	c.acl.mu.Unlock()
	c.agents.restart()
	c.certs.restart()
	c.hist.DeclareGap() // the history was stopped on purpose: the next line stored tells it, however short the state was
	c.hist.Resume()
	c.mu.Lock()
	c.gen++ // with the state, in one critical section: a cycle that begins after reads a cluster at the address that stands
	c.health.ClusterChanged = nil
	c.mu.Unlock()
	c.kickAllCerts() // after the state is lowered: a reading made during it reads nothing
	c.log.Info("the cluster answers with the id the history keeps again", "id", cur.Expected, "since", cur.Since)
}

// changedError is the reason given as the topology error while the state lasts.
func changedError(ch *ClusterChange) string {
	return fmt.Sprintf("cluster_changed: the cluster answers for the id %q, the history keeps %q", ch.Received, ch.Expected)
}

// noteRefused records a topology that was read and not kept, as a topology that failed: the last reading stays
// the one served, and it grows stale. why is the reason of the refusal, "" when the state of the cluster change says it.
func (c *Cluster) noteRefused(at, ms int64, why string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if why == "" && c.health.ClusterChanged != nil {
		why = changedError(c.health.ClusterChanged)
	}
	c.health.LastTopologyAt, c.health.LastTopologyOK, c.health.TopologyDuration = at, false, ms
	c.health.TopologyError = why
	c.health.TopologyFailures++
}
