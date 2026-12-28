package collector

import (
	"context"
	"slices"
	"time"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/offsetstream"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// OffsetStream is the reading of the internal topic __consumer_offsets, as the collector uses it:
// an *offsetstream.Stream is one, and so is the stream that a simulated cluster plays.
type OffsetStream interface {
	Status() offsetstream.Status
	Group(name string) (offsetstream.GroupInfo, bool)
	Commits(group string) ([]offsetstream.PartitionCommit, bool)
	RebalancesSince(seq uint64) []offsetstream.Rebalance
	PerMinuteAll() map[string][]uint32
	Seed(group string, m offsetstream.Membership, observedAt time.Time) bool
	ObserveState(group, state string)
	Close()
}

var _ OffsetStream = (*offsetstream.Stream)(nil)

// The state of the stream is that of the package, in words; "off" when there is none.
const StreamOff = "off"

// maxCaptures bounds what the collector remembers of the captures that read the groups: the last
// hour at the pace of the default, which is far more than the stream is ever late.
const maxCaptures = 120

// streamRetry is the least time between two tries to open a stream that did not start.
const streamRetry = time.Minute

// described is a capture that read the groups: when it began to ask for them and when it had its
// answers (ms), and whether the stream covered it, that is whether it left to the stream the changes
// of the groups. A rebalance written between from and to may or may not be in what it saw.
type described struct {
	from, to int64
	covered  bool
}

// exactTrail is what the collector remembers of what it took from the stream, between two
// captures. It is owned by CollectTopology (one at a time).
type exactTrail struct {
	// live and gaps are those of the stream at the last capture: the stream covers a capture when it
	// was live at the one before too, and no loss of data was reported since.
	live bool
	gaps uint64
	// seq is the last rebalance of the stream taken; pending are those that wait for a capture to
	// carry them (dated after the one that took them in, or for the next to say).
	seq     uint64
	pending []offsetstream.Rebalance
	// captures are the last ones, oldest first.
	captures []described
	// rewSeq is the last rewind of the stream taken; rewPending are those that wait to be told (see rewinds.go).
	rewSeq     uint64
	rewPending []offsetstream.Rewind
	// forgSeq is the last aggregate of erased positions taken, forgPending those that wait to be told, forgLate
	// that some were lost before the capture took them (see removed.go).
	forgSeq     uint64
	forgPending []offsetstream.Forgotten
	forgLate    bool
}

// startStream opens the stream of __consumer_offsets of the cluster, before the first capture
// describes the groups: what is written after is then in the stream. A cluster without one reads
// the groups from the captures alone, as before; one whose stream did not open is tried again
// by the captures, once a minute at most.
func (c *Cluster) startStream(ctx context.Context) {
	c.topoMu.Lock() // a refresh may be reading
	defer c.topoMu.Unlock()
	c.beginStream(ctx)
}

// beginStream is startStream for a caller that holds topoMu, or is the only one to use the trail. What the collector
// remembers of the stream starts over; the stream given in the options is the one in use again, and its two
// cursors (the last rebalance and the last rewind taken) are kept, for it goes on numbering after them whatever the
// collector forgets: it has no way to forget what it read, and starting them over would take every record again.
func (c *Cluster) beginStream(ctx context.Context) {
	fresh := exactTrail{}
	if c.injected != nil {
		fresh.seq, fresh.rewSeq, fresh.forgSeq = c.trail.seq, c.trail.rewSeq, c.trail.forgSeq
	}
	c.trail = fresh
	c.streamCtx = ctx
	s := c.injected
	if s == nil {
		s = c.openStream()
	}
	c.mu.Lock()
	c.stream = s
	c.mu.Unlock()
}

// openStream opens the stream of a cluster that reads Kafka, nil when it does not read it or when it
// does not open. The caller holds topoMu, or is the start of the collection.
func (c *Cluster) openStream() OffsetStream {
	if c.cfg.Sim != "" || !c.cfg.ReadsConsumerOffsets() || c.streamCtx == nil || c.streamCtx.Err() != nil {
		return nil
	}
	c.streamTried = c.clk.Now()
	opts, err := kafkaclient.Options(c.cfg)
	if err == nil {
		var st *offsetstream.Stream
		if st, err = offsetstream.Start(c.streamCtx, opts, offsetstream.Options{Clock: c.clk, Logger: c.log}); err == nil {
			c.streamErr = ""
			return st
		}
	}
	if err.Error() != c.streamErr { // said when it changes: the next try is a minute away
		c.log.Warn("the stream of __consumer_offsets did not start, the captures are used", "err", err)
	}
	c.streamErr = err.Error()
	return nil
}

// retryStream tries again to open a stream that did not start, a minute after the last try.
func (c *Cluster) retryStream() OffsetStream {
	if c.injected != nil || c.clk.Now().Sub(c.streamTried) < streamRetry {
		return nil
	}
	s := c.openStream()
	if s != nil {
		c.mu.Lock()
		c.stream = s
		c.mu.Unlock()
	}
	return s
}

// stopStream closes the stream the collector opened; one it was given is its owner's.
func (c *Cluster) stopStream() {
	if c.injected != nil { // its owner closes it, and it goes on telling
		return
	}
	c.mu.Lock()
	s := c.stream
	c.stream = nil
	c.mu.Unlock()
	if s != nil {
		s.Close()
	}
}

// OffsetStream returns the stream of __consumer_offsets, nil when the cluster has none.
func (c *Cluster) OffsetStream() OffsetStream {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.stream
}

// classic says that the stream tells the group: the groups of the consumer protocol of KIP-848
// write other records, which the stream leaves.
func classic(g *source.Group) bool { return g.Type == "" || g.Type == "classic" }

// bounds are when the groups of a capture were asked and when they had answered. A source that does
// not say has them at the date of the capture.
func bounds(topo *source.Topology) (from, to int64) {
	from, to = topo.GroupsFrom, topo.GroupsAt
	if from == 0 {
		from = topo.At
	}
	return from, max(to, from)
}

// What becomes of a rebalance of the stream.
type fate int

const (
	// fateTold: a capture deduced it (certainly), the stream says no more of it.
	fateTold fate = iota
	// fateWaits: no capture has said what it saw of it yet, or it is dated after the one that has it.
	fateWaits
	// fateWrite: the stream is the one to say it.
	fateWrite
)

// fateOf says what becomes of a rebalance at the date at (ms), seen from the capture that is being
// made (at the date topoAt). The first capture that may have seen it is the one that read the
// groups until a date after it. If that capture certainly saw it (it asked for the groups after) the
// one who tells it is that capture: the stream when it covered it, else the capture deduced it. If
// it may or may not have, the next capture did when it did not: it is the stream's unless both
// left it to the deduction. Where it is not certain, the rebalance is told rather than lost.
func fateOf(captures []described, at, topoAt int64) fate {
	i := slices.IndexFunc(captures, func(c described) bool { return c.to >= at })
	if i < 0 {
		return fateWaits
	}
	dated := func() fate {
		if at > topoAt { // the next capture gives it its date
			return fateWaits
		}
		return fateWrite
	}
	f := captures[i]
	switch {
	case at <= f.from:
		if f.covered {
			return dated()
		}
		return fateTold
	case i+1 < len(captures):
		if f.covered || captures[i+1].covered {
			return dated()
		}
		return fateTold
	}
	return fateWaits // the next capture says: the groups were asked after the date of this one, which gives it its own
}

// exactFor gives what the stream tells of the groups at this capture: the rebalances that go with
// the capture, and the groups whose changes they explain, which the capture does not deduce. It
// also gives the stream the groups as the capture saw them, so that it never holds less than the
// captures know. done is called once the capture is stored: the rebalances are then taken for good.
// It also gives what the log of the metadata holds for the capture, when the cluster declares its
// controllers (see metaFor): the dates of its events if the log covered the window, the events only the log
// sees, a gap of the log. The Exact is then made even for a cluster without a stream. With none, it is nil.
func (c *Cluster) exactFor(topo *source.Topology) (*store.Exact, func()) {
	meta, metaDone := c.metaFor(topo)
	ex, streamDone := c.streamExactFor(topo)
	if meta != nil {
		if ex == nil { // the log of the metadata speaks whatever the cluster does with its groups
			ex = &store.Exact{}
		}
		meta.apply(ex)
	}
	rewinds, removals, rewindsDone := c.rewindsAndRemovals(topo)
	if len(rewinds) > 0 || len(removals) > 0 {
		if ex == nil { // the captures tell a rewind whatever the cluster does with its stream
			ex = &store.Exact{}
		}
		ex.Rewinds, ex.Removals = rewinds, removals
	}
	beyond, beyondDone := c.beyondFor()
	if len(beyond) > 0 {
		if ex == nil {
			ex = &store.Exact{}
		}
		ex.BeyondEnds = beyond
	}
	changes, changesDone := c.clientChangesFor()
	if len(changes) > 0 {
		if ex == nil {
			ex = &store.Exact{}
		}
		ex.ClientChanges = changes
	}
	return ex, func() { streamDone(); metaDone(); rewindsDone(); beyondDone(); changesDone() }
}

// streamExactFor is exactFor for the stream of __consumer_offsets alone.
func (c *Cluster) streamExactFor(topo *source.Topology) (ex *store.Exact, done func()) {
	s := c.OffsetStream()
	if s == nil {
		if s = c.retryStream(); s == nil {
			return nil, func() {}
		}
	}
	st := s.Status()
	live := st.State == offsetstream.Live
	tr := &c.trail
	from, to := bounds(topo)
	// The stream tells a capture when it was live at the one before too and when nothing was lost
	// since: a loss of data is a hole in what it read, which the captures deduce.
	covered := live && tr.live && st.Gaps == tr.gaps
	for i := range topo.Groups {
		g := &topo.Groups[i]
		if !classic(g) {
			continue
		}
		s.ObserveState(g.Name, g.State)
		// A seed stands until the stream reads the group: while it is live, whatever the group did
		// since is a record it reads, so a newer seed would only race with that record, and the
		// rebalance it carries would be taken for one the seed already shows. It is the membership as
		// it was before the groups were asked: a record written while they were read is a rebalance
		// against it, rather than one it already shows.
		if gi, held := s.Group(g.Name); g.ProtocolType != "" && !(live && held && (gi.FromStream || gi.Seeded)) { // described: its coordinator answered
			s.Seed(g.Name, membershipOf(g), time.UnixMilli(from))
		}
	}
	captures := append(slices.Clone(tr.captures[max(len(tr.captures)-maxCaptures+1, 0):]), described{from, to, covered})
	seq := tr.seq
	var due, keep []offsetstream.Rebalance
	explained := map[string]bool{}
	for _, r := range slices.Concat(tr.pending, s.RebalancesSince(tr.seq)) {
		seq = max(seq, r.Seq)
		at := r.At.UnixMilli()
		switch fateOf(captures, at, topo.At) {
		case fateWrite:
			due = append(due, r)
		case fateWaits:
			keep = append(keep, r)
		default:
			continue
		}
		// What explains a change of the group in this capture is a rebalance dated since the one before.
		if at <= to && (len(captures) < 2 || at > captures[len(captures)-2].from) {
			explained[r.Group] = true
		}
	}
	ex = &store.Exact{Rebalances: rebalancesOf(due)}
	if covered {
		ex.Tells = func(g *source.Group) bool {
			if !classic(g) {
				return false
			}
			gi, held := s.Group(g.Name) // a group the stream does not hold is told by no one
			return held && !gi.MembersUntracked
		}
		ex.Explained = func(g *source.Group) bool { return explained[g.Name] && ex.Tells(g) }
	}
	return ex, func() {
		tr.live, tr.gaps, tr.seq, tr.pending, tr.captures = live, st.Gaps, seq, keep, captures
		if !covered {
			c.rebal.markUncovered(to)
		}
	}
}

// membershipOf is the membership of a group as a capture described it.
func membershipOf(g *source.Group) offsetstream.Membership {
	m := offsetstream.Membership{Generation: -1, ProtocolType: g.ProtocolType, Protocol: g.Protocol,
		Members: make([]offsetstream.Member, 0, len(g.Members))}
	for _, x := range g.Members {
		m.Members = append(m.Members, offsetstream.Member{ID: x.ID, InstanceID: x.InstanceID})
	}
	return m
}

// assignOf is the time of the assignment of a rebalance, 0 when the stream could not date it.
func assignOf(r offsetstream.Rebalance) int64 {
	if r.AssignKnown {
		return r.AssignMs
	}
	return 0
}

// rebalancesOf words the rebalances of the stream for the journal. A member is named by its
// instance id when it is a static one: its member id changes at each restart.
func rebalancesOf(list []offsetstream.Rebalance) []store.Rebalance {
	name := func(ms []offsetstream.Member) []string {
		out := make([]string, 0, len(ms))
		for _, m := range ms {
			if m.InstanceID != "" {
				out = append(out, m.InstanceID)
			} else {
				out = append(out, m.ID)
			}
		}
		return out
	}
	out := make([]store.Rebalance, 0, len(list))
	for _, r := range list {
		out = append(out, store.Rebalance{At: r.At.UnixMilli(), Group: r.Group, Generation: r.Generation, Previous: r.PreviousGeneration,
			Baseline: r.Baseline, Joined: name(r.Joined), Left: name(r.Left), Members: r.Members, Protocol: r.Protocol,
			DurationMs: r.Duration.Milliseconds(), Leader: r.Leader, LeaderClientID: r.LeaderClientID, LeaderHost: r.LeaderHost,
			AssignMs: assignOf(r)})
	}
	return out
}
