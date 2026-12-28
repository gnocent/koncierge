package sim

import (
	"fmt"
	"time"

	"koncierge/internal/offsetstream"
)

// Stuck is a group whose members are present and commit, and whose positions no longer move: each
// round it commits the offset it already had (a consumer whose processing is wedged, but whose
// heartbeat and commits go on), while the production continues, so its lag grows. Kafka sees it Stable
// with its members. SetGroupBehaviour gives it to a group from its current positions; another
// behaviour sets it going again.
//
// A group created Stuck by a spec was stuck before the stream began: the stream never saw it advance,
// so Koncierge judges nothing of it (as with a real group, "indéterminé" until two advances are seen).
// To see it judged, create it running and have a Script step make it Stuck.
const Stuck Behaviour = "stuck"

// noteStuck follows a change of behaviour of g at at (mu held): the group stuck last advanced at the
// last round it made before, which the stream dates its advance.
func (c *Cluster) noteStuck(g *group, was Behaviour, at time.Time) {
	switch {
	case g.behaviour == Stuck && was != Stuck:
		g.stuckAt = at.Truncate(g.period())
	case g.behaviour != Stuck:
		g.stuckAt = time.Time{}
	}
}

// stuckAdvances gives the last two instants at which the stream saw the position of a stuck group move:
// its last round before it froze, and the one before when the stream saw it (mu held). None when it was
// not seen to move since the stream began, or since the group began to commit.
func (c *Cluster) stuckAdvances(g *group) (last, prev time.Time) {
	from := laterOf(g.commitsFrom, c.offsets.started)
	if g.stuckAt.IsZero() || g.stuckAt.Before(from) {
		return time.Time{}, time.Time{}
	}
	last = g.stuckAt
	if before := last.Add(-g.period()); !before.Before(from) {
		prev = before
	}
	return last, prev
}

// advanceDate is when the stream saw the position of g on p move for the last time, given the last
// round of the group (at, mu held): the one of its last commit, except for a stuck group, whose
// commits move nothing.
func (c *Cluster) advanceDate(g *group, topic string, p *partition, at time.Time) time.Time {
	if g.behaviour == Stuck {
		last, _ := c.stuckAdvances(g)
		return last
	}
	return c.commitDate(g, topic, p, at)
}

// keptRewinds bounds the rewinds the stream of the simulator keeps for its caller to take.
const keptRewinds = 10_000

// rewound notes in the stream a commit of g that puts the position of a partition back from old to
// now (mu held), as the real stream does for each commit below the offset it held. A commit that does
// not go back, or one the stream was not there to see (it has not started), is not a rewind.
func (c *Cluster) rewound(g *group, topic string, partition int32, old, now int64, at time.Time) {
	if c.offsets == nil || old == noCommit || now >= old {
		return
	}
	o := c.offsets
	o.rewindSeq++
	o.rewinds = append(o.rewinds, offsetstream.Rewind{Seq: o.rewindSeq, Group: g.name, Topic: topic, Partition: partition, Old: old, New: now, At: at})
	if len(o.rewinds) > keptRewinds {
		o.rewinds = o.rewinds[len(o.rewinds)-keptRewinds:]
	}
}

// RewindsSince gives the rewinds with a Seq above seq: the commits that put a position back, from
// RewindGroup and from the offsets that a caller writes to a group without members (OffsetsCommit).
func (s *OffsetStream) RewindsSince(seq uint64) []offsetstream.Rewind {
	s.c.sync()
	s.c.mu.Lock()
	defer s.c.mu.Unlock()
	var out []offsetstream.Rewind
	for _, r := range s.c.offsets.rewinds {
		if r.Seq > seq {
			out = append(out, r)
		}
	}
	return out
}

// RewindGroup puts back by back messages the position of g on every partition it has one on, as an
// administration tool does (kafka-consumer-groups --reset-offsets) or a client that seeks: nothing
// goes through Koncierge, so no audit entry holds it. The stream, once started, sees the commits. A
// running group then reads again from there, Growing: it takes the messages back at half the production
// unless it has a rate of its own, and its lag shows what is to be read again. A stopped group stays stopped.
func (c *Cluster) RewindGroup(name string, back int64) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	g := c.byGroup[name]
	if g == nil {
		return fmt.Errorf("sim: unknown group %q", name)
	}
	if back <= 0 {
		return fmt.Errorf("sim: group %q: cannot rewind by %d", name, back)
	}
	now := c.now()
	c.reanchor(g, now)
	moved := false
	for _, topic := range g.topics {
		tp := c.byName[topic]
		a := c.anchorsFor(g, tp, now)
		for i := range tp.parts {
			old := a[i].commit
			if old == noCommit || old == 0 {
				continue
			}
			c.rewound(g, topic, tp.parts[i].id, old, max(0, old-back), now)
			a[i] = anchor{commit: max(0, old-back), at: now}
			moved = true
		}
	}
	if !moved {
		return fmt.Errorf("sim: group %q has no position to put back", name)
	}
	if was := g.behaviour; was != Stopped {
		g.behaviour = Growing
		c.regroup(g, was, now)
	}
	return nil
}

// CommitBeyondEnd makes g commit over messages past the end of the log of every partition it reads, as
// a tool or a client that writes a wrong offset does (Kafka accepts it: the lag then reads 0). The
// commit holds until the production reaches it, whatever the behaviour of the group.
func (c *Cluster) CommitBeyondEnd(name string, over int64) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	g := c.byGroup[name]
	if g == nil {
		return fmt.Errorf("sim: unknown group %q", name)
	}
	if over <= 0 {
		return fmt.Errorf("sim: group %q: cannot commit %d past the end", name, over)
	}
	now := c.now()
	c.reanchor(g, now)
	for _, topic := range g.topics {
		tp := c.byName[topic]
		a := c.anchorsFor(g, tp, now)
		for i := range tp.parts {
			a[i] = anchor{commit: tp.parts[i].endAt(now) + over, at: now}
		}
	}
	return nil
}

// rewindSpec is small and two groups whose positions are moved from outside Koncierge, for the
// interface of the journal (preset rewind): commandes-notifications reads commandes.validees.v3 (6
// partitions) and is put back by 200,000 messages on each 20 s after the creation of the cluster;
// audit-archivage reads audit.evenements (1 partition) and commits a million messages past its end
// 25 s after. Neither is stopped: the first reads again from where it was put, the second stays where
// it wrote. relance has no member: the offsets that Koncierge writes to it are a rewind by Koncierge.
func rewindSpec() Spec {
	s := smallSpec()
	s.Topics = append(s.Topics,
		TopicSpec{Name: "commandes.validees.v3", Partitions: 6, RF: 3, RateMsgsPerSec: 50},
		TopicSpec{Name: "audit.evenements", Partitions: 1, RF: 3, RateMsgsPerSec: 2})
	s.Groups = append(s.Groups,
		GroupSpec{Name: "commandes-notifications", Topics: []string{"commandes.validees.v3"}, Members: 3},
		GroupSpec{Name: "audit-archivage", Topics: []string{"audit.evenements"}, Members: 1},
		// Without members: Koncierge may reset it (the audit link of the journal).
		GroupSpec{Name: "relance", Topics: []string{"commandes.validees.v3"}, Behaviour: Stopped})
	s.Script = Script{
		{20 * time.Second, func(c *Cluster) { _ = c.RewindGroup("commandes-notifications", 200_000) }},
		{25 * time.Second, func(c *Cluster) { _ = c.CommitBeyondEnd("audit-archivage", 1_000_000) }},
	}
	return s
}

// verdictsSpec is small's topics and nine groups, one for each verdict of a group (preset verdicts):
//   - archivage-sessions: retention. Stopped, on a topic kept 5 minutes, 4,000 messages a partition behind
//     where 3,000 are kept: its position is before the start of the log from the first reading;
//   - commandes-facturation: stuck. Three members commit and read, then 20 s after the creation they
//     commit the same offset again while the production goes on; the window of the advances is 5 minutes,
//     so the verdict comes at about 5 min 30 s;
//   - reporting-mensuel: stopped. No member, 600 messages a partition behind;
//   - signaux-fraude: hot partition. Assigns its partitions itself and commits, except on partition 4,
//     600 messages behind and further every second, the other five a few messages behind;
//   - notifications-push: slow. Two members read 15 msg/s of 40 produced: the lag grows, said after 2 min;
//   - paiements-svc: healthy. Two members, up to date;
//   - referentiel-clients: idle. No member and no position (a group Kafka still lists, whose offsets expired):
//     nothing to read;
//   - ancien-chargeur: unknown. Assigns its partitions itself and no commit was seen since Koncierge looks,
//     with 120 messages a partition behind (never two advances: it stays unknown);
//   - suivi-livraisons: unsettled. Three members, up to date, one of which leaves and comes back every minute,
//     which only the stream of __consumer_offsets tells.
func verdictsSpec() Spec {
	s := smallSpec()
	s.Topics = append(s.Topics,
		TopicSpec{Name: "commandes.validees.v3", Partitions: 6, RF: 3, RateMsgsPerSec: 60},
		TopicSpec{Name: "sessions.expirees", Partitions: 2, RF: 3, RateMsgsPerSec: 20, Retention: 5 * time.Minute},
		TopicSpec{Name: "signaux.fraude", Partitions: 6, RF: 3, RateMsgsPerSec: 30},
		TopicSpec{Name: "notifications.push", Partitions: 4, RF: 3, RateMsgsPerSec: 40})
	s.Groups = []GroupSpec{
		{Name: "archivage-sessions", Topics: []string{"sessions.expirees"}, Behaviour: Stopped, Lag: 4000},
		{Name: "commandes-facturation", Topics: []string{"commandes.validees.v3"}, Members: 3},
		{Name: "reporting-mensuel", Topics: []string{"commandes.validees.v3"}, Behaviour: Stopped, Lag: 600},
		{Name: "signaux-fraude", Topics: []string{"signaux.fraude"}, Manual: true, CommitEvery: 20 * time.Second, Frozen: []int32{4}, Lag: 600},
		{Name: "notifications-push", Topics: []string{"notifications.push"}, Members: 2, Behaviour: Growing, RateMsgsPerSec: 15, Lag: 500},
		{Name: "paiements-svc", Topics: []string{"payments"}, Members: 2},
		{Name: "referentiel-clients", Behaviour: Stopped},
		{Name: "ancien-chargeur", Topics: []string{"payments"}, Manual: true, Behaviour: Stopped, Lag: 120},
		{Name: "suivi-livraisons", Topics: []string{"payments"}, Members: 3, RebalanceEvery: time.Minute, RebalanceTook: 2 * time.Second},
	}
	s.Script = Script{{20 * time.Second, func(c *Cluster) { _ = c.SetGroupBehaviour("commandes-facturation", Stuck) }}}
	return s
}
