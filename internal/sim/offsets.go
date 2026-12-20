package sim

import (
	"slices"
	"time"

	"koncierge/internal/offsetstream"
)

// The simulated cluster plays the stream of __consumer_offsets that a collector reads on a real
// one, with no network and no topic: the rebalances of its groups (when their members or their
// behaviour change) at their own date, and the commits of the groups that are not stopped, one
// round of commits to every partition they read each commitPeriod. It starts when a collector
// asks for it, as the real one starts when Koncierge does, and holds what happens after.

const (
	// commitPeriod is the time between two rounds of commits of a group that commits at each
	// reading; the groups that have a CommitEvery of their own keep it.
	commitPeriod = 5 * time.Second
	// rebalanceTook is how long a simulated rebalance lasts.
	rebalanceTook = 3 * time.Second
	// streamWindow is the span of the count of commits by minute, and keptRebalances the length
	// of the list of a group, as the real stream has them.
	streamWindow   = 15
	keptRebalances = 20
	// keptLog bounds the rebalances played, all groups together.
	keptLog = 1000
)

type offsetStream struct {
	started time.Time
	seq     uint64
	log     []offsetstream.Rebalance // all groups, in order
	// rewinds are the commits that put a position back, in order, and rewindSeq the last Seq given (stuck.go).
	rewinds   []offsetstream.Rewind
	rewindSeq uint64
	// forgets are the aggregates of null values (the positions erased), in order, and forgetSeq the last Seq given (suite.go).
	forgets   []offsetstream.Forgotten
	forgetSeq uint64
}

// OffsetStream is the stream of __consumer_offsets of the cluster. The first call starts it. It
// has the methods of the real one that a collector uses.
func (c *Cluster) OffsetStream() *OffsetStream {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.offsets == nil {
		c.offsets = &offsetStream{started: c.now()}
	}
	return &OffsetStream{c}
}

// OffsetStream is the view of a simulated cluster as the reading of __consumer_offsets.
type OffsetStream struct{ c *Cluster }

// rebalanced notes a rebalance of g to the members now (mu held); went are those before.
func (c *Cluster) rebalanced(g *group, at time.Time, now, went []string) {
	g.generation++
	if g.rebal.consumer {
		g.rebal.epoch++
		g.rebal.since = at
	}
	if c.offsets == nil || !g.telling() { // the stream does not tell a group of the consumer protocol, nor a share or a streams one
		return
	}
	o := c.offsets
	o.seq++
	r := offsetstream.Rebalance{Seq: o.seq, Group: g.name, At: at, Generation: g.generation, PreviousGeneration: g.generation - 1,
		Members: len(now), Protocol: g.protocol, Duration: g.rebal.duration()}
	for _, id := range now {
		if !slices.Contains(went, id) {
			r.Joined = append(r.Joined, c.streamMember(g, id))
		}
	}
	for _, id := range went {
		if !slices.Contains(now, id) {
			r.Left = append(r.Left, c.streamMember(g, id))
		}
	}
	if len(now) > 0 { // the leader of a group that has members; an empty generation names none
		lead := c.streamMember(g, now[g.leaderRank(len(now))])
		r.Leader, r.LeaderClientID, r.LeaderHost = lead.ID, lead.ClientID, lead.ClientHost
		r.AssignMs, r.AssignKnown = g.rebal.assignTime().Milliseconds(), true
	}
	o.log = append(o.log, r)
	if len(o.log) > keptLog {
		o.log = o.log[len(o.log)-keptLog:]
	}
}

// regroup follows a change of behaviour of g (mu held): a group that stops leaves, with its
// commits, and one that starts again joins.
func (c *Cluster) regroup(g *group, was Behaviour, at time.Time) {
	c.noteStuck(g, was, at)
	if g.manual {
		// No member joins or leaves: only its commits start or stop.
		switch {
		case was != Stopped && g.behaviour == Stopped:
			g.commitsTo = at
		case was == Stopped && g.behaviour != Stopped:
			g.commitsFrom, g.commitsTo = at, time.Time{}
		}
		return
	}
	switch {
	case was != Stopped && g.behaviour == Stopped:
		g.commitsTo = at
		c.rebalanced(g, at, nil, g.memberIDs)
	case was == Stopped && g.behaviour != Stopped:
		g.commitsFrom, g.commitsTo = at, time.Time{}
		c.rebalanced(g, at, g.memberIDs, nil)
	}
}

// period is the time between two rounds of commits of g.
func (g *group) period() time.Duration {
	if g.every > 0 {
		return g.every
	}
	return commitPeriod
}

// partitions is the number of partitions g reads (mu held).
func (c *Cluster) groupPartitions(g *group) int {
	n := 0
	for _, name := range g.topics {
		n += len(c.byName[name].parts)
	}
	return n
}

// commitsBetween counts the commits of g in [a, b): the rounds it made, each of every partition.
// A round is made at each multiple of the period.
func (c *Cluster) commitsBetween(g *group, a, b time.Time) uint32 {
	if g.commitsFrom.IsZero() { // it never committed
		return 0
	}
	a = laterOf(a, laterOf(g.commitsFrom, c.offsets.started))
	if !g.commitsTo.IsZero() && g.commitsTo.Before(b) {
		b = g.commitsTo
	}
	if !b.After(a) {
		return 0
	}
	p := g.period()
	rounds := roundsBefore(b, p) - roundsBefore(a, p)
	return uint32(max(rounds, 0)) * uint32(c.groupPartitions(g))
}

// roundsBefore counts the multiples of p before x, since the epoch.
func roundsBefore(x time.Time, p time.Duration) int {
	n := x.UnixNano()
	k := n / int64(p)
	if n%int64(p) != 0 {
		k++
	}
	return int(k)
}

func laterOf(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// lastRound is the date of the last round of commits of g at now, zero when it made none since the
// stream began.
func (c *Cluster) lastRound(g *group, now time.Time) time.Time {
	to := now
	if !g.commitsTo.IsZero() && g.commitsTo.Before(to) {
		to = g.commitsTo
	}
	at := to.Truncate(g.period())
	if g.commitsFrom.IsZero() || at.Before(laterOf(g.commitsFrom, c.offsets.started)) {
		return time.Time{}
	}
	return at
}

// Status says the stream is live: a simulated one never fails.
func (s *OffsetStream) Status() offsetstream.Status {
	s.c.sync()
	s.c.mu.Lock()
	defer s.c.mu.Unlock()
	now := s.c.now()
	st := offsetstream.Status{State: offsetstream.Live, StartedAt: s.c.offsets.started,
		UnknownKeys: map[int16]uint64{}, UnknownCommitValues: map[int16]uint64{}, UnknownGroupValues: map[int16]uint64{}}
	for _, g := range s.c.groups {
		if at := s.c.lastRound(g, now); !at.IsZero() {
			st.Groups++
			st.Partitions += s.c.groupPartitions(g)
			st.LastRecordAt = laterOf(st.LastRecordAt, at)
		}
	}
	return st
}

// Group is what the stream holds of a group: its membership, its last rebalances, and its commits.
func (s *OffsetStream) Group(name string) (offsetstream.GroupInfo, bool) {
	s.c.sync()
	s.c.mu.Lock()
	defer s.c.mu.Unlock()
	g := s.c.byGroup[name]
	if g == nil {
		return offsetstream.GroupInfo{}, false
	}
	now := s.c.now()
	gi := offsetstream.GroupInfo{Name: name, FromStream: true, PerMinute: make([]uint32, streamWindow)}
	gi.Generation, gi.ProtocolType, gi.Protocol = g.generation, "consumer", g.protocol
	if g.manual {
		gi.Generation, gi.ProtocolType, gi.Protocol = 0, "", ""
	}
	if g.behaviour != Stopped && !g.manual {
		for _, m := range s.c.members(g) {
			gi.Members = append(gi.Members, s.c.streamMember(g, m.ID))
		}
		if len(gi.Members) > 0 && g.telling() {
			lead := gi.Members[g.leaderRank(len(gi.Members))]
			gi.Leader, gi.AssignMs, gi.AssignKnown = lead.ID, g.rebal.assignTime().Milliseconds(), true
		}
	}
	for _, r := range s.c.offsets.log {
		if r.Group == name {
			gi.Rebalances = append(gi.Rebalances, r)
		}
	}
	gi.Rebalances = gi.Rebalances[max(len(gi.Rebalances)-keptRebalances, 0):]
	if at := s.c.lastRound(g, now); !at.IsZero() {
		gi.LastCommit, gi.Partitions = at, s.c.groupPartitions(g)
		gi.LastAdvance, gi.PrevAdvance = s.c.advances(g, at)
	}
	minute := now.Truncate(time.Minute)
	for i := range gi.PerMinute {
		from := minute.Add(-time.Duration(streamWindow-1-i) * time.Minute)
		to := from.Add(time.Minute)
		if to.After(now) {
			to = now
		}
		gi.PerMinute[i] = s.c.commitsBetween(g, from, to)
	}
	// The window is only the last of what the stream counted: the total is its whole life.
	gi.CommitsTotal = uint64(s.c.commitsBetween(g, s.c.offsets.started, now))
	if gi.CommitsTotal == 0 && len(gi.Rebalances) == 0 {
		return offsetstream.GroupInfo{}, false
	}
	return gi, true
}

// Advances gives, for each partition the group reads, the date of its last advance: the one of its
// last commit (see commitDate), a partition that a manual group no longer commits being dated at the
// first round that the stream saw. A group that moves nowhere has none.
func (s *OffsetStream) Advances(name string) ([]offsetstream.PartitionAdvance, bool) {
	s.c.sync()
	s.c.mu.Lock()
	defer s.c.mu.Unlock()
	g := s.c.byGroup[name]
	if g == nil {
		return nil, false
	}
	at := s.c.lastRound(g, s.c.now())
	if at.IsZero() {
		return nil, false
	}
	var out []offsetstream.PartitionAdvance
	if last, _ := s.c.advances(g, at); last.IsZero() {
		return out, true
	}
	for _, topic := range g.topics {
		for i := range s.c.byName[topic].parts {
			p := &s.c.byName[topic].parts[i]
			out = append(out, offsetstream.PartitionAdvance{Topic: topic, Partition: p.id, At: s.c.advanceDate(g, topic, p, at)})
		}
	}
	return out, true
}

// Commits gives the last offset of each partition the group reads, each committed at the last round,
// except the partitions that a manual group no longer commits (see commitDate).
func (s *OffsetStream) Commits(name string) ([]offsetstream.PartitionCommit, bool) {
	s.c.sync()
	s.c.mu.Lock()
	defer s.c.mu.Unlock()
	g := s.c.byGroup[name]
	if g == nil {
		return nil, false
	}
	now := s.c.now()
	at := s.c.lastRound(g, now)
	if at.IsZero() {
		return nil, false
	}
	sum := s.c.groupRate(g)
	var out []offsetstream.PartitionCommit
	for _, topic := range g.topics {
		tp := s.c.byName[topic]
		anchors := s.c.anchorsFor(g, tp, now)
		for i := range tp.parts {
			p := &tp.parts[i]
			out = append(out, offsetstream.PartitionCommit{Topic: topic, Partition: p.id, Offset: g.commitAt(topic, p, anchors[i], sum, at), At: s.c.commitDate(g, topic, p, at)})
		}
	}
	return out, true
}

// RebalancesSince gives the rebalances with a Seq above seq.
func (s *OffsetStream) RebalancesSince(seq uint64) []offsetstream.Rebalance {
	s.c.sync()
	s.c.mu.Lock()
	defer s.c.mu.Unlock()
	var out []offsetstream.Rebalance
	for _, r := range s.c.offsets.log {
		if r.Seq > seq {
			out = append(out, r)
		}
	}
	return out
}

// PerMinuteAll gives the commits by minute of every group that has any.
func (s *OffsetStream) PerMinuteAll() map[string][]uint32 {
	s.c.sync()
	s.c.mu.Lock()
	names := make([]string, 0, len(s.c.groups))
	for _, g := range s.c.groups {
		names = append(names, g.name)
	}
	s.c.mu.Unlock()
	out := map[string][]uint32{}
	for _, n := range names {
		if gi, ok := s.Group(n); ok && gi.CommitsTotal > 0 {
			out[n] = gi.PerMinute
		}
	}
	return out
}

// Seed and ObserveState do nothing: the simulator knows its groups. Close either.
func (s *OffsetStream) Seed(string, offsetstream.Membership, time.Time) bool { return false }
func (s *OffsetStream) ObserveState(string, string)                          {}
func (s *OffsetStream) Close()                                               {}
