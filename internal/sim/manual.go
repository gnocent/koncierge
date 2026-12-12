package sim

import "time"

// The preset manual: consumers that assign their partitions themselves (assign(), Flink, Spark). Kafka
// sees such a group Empty, with no member and no protocol type, whatever it does, so only its commits
// say whether it runs.

// manualSpec is small and four of those consumers, over topics that are written to: the commits of an
// active one move with the production.
//   - ledger-sink: active, a commit every 20 s on ledger.entries;
//   - nightly-export: active, then stopped after 3 minutes (its commits freeze): inactive once five
//     minutes have passed without an advance;
//   - fraud-feed: active, except on the partition 4 of fraud.signals, which it no longer commits
//     (a partition behind, the group still reads);
//   - legacy-loader: stopped from the start, nothing is known of when it last committed.
func manualSpec() Spec {
	s := smallSpec()
	s.Topics = append(s.Topics,
		TopicSpec{Name: "ledger.entries", Partitions: 6, RF: 3, RateMsgsPerSec: 20},
		TopicSpec{Name: "exports.requests", Partitions: 4, RF: 3, RateMsgsPerSec: 5},
		TopicSpec{Name: "fraud.signals", Partitions: 6, RF: 3, RateMsgsPerSec: 30})
	s.Groups = append(s.Groups,
		GroupSpec{Name: "ledger-sink", Manual: true, Topics: []string{"ledger.entries"}, CommitEvery: 20 * time.Second},
		GroupSpec{Name: "nightly-export", Manual: true, Topics: []string{"exports.requests"}, CommitEvery: 20 * time.Second},
		GroupSpec{Name: "fraud-feed", Manual: true, Topics: []string{"fraud.signals"}, CommitEvery: 20 * time.Second, Frozen: []int32{4}, Lag: 600},
		GroupSpec{Name: "legacy-loader", Manual: true, Topics: []string{"payments"}, Behaviour: Stopped, Lag: 120})
	s.Script = Script{{3 * time.Minute, func(c *Cluster) { c.SetGroupBehaviour("nightly-export", Stopped) }}}
	return s
}

// tpart is a partition of a topic: a group that reads two topics holds two partitions 3.
type tpart struct {
	topic string
	id    int32
}

// frozenOf is the set of the partitions a group no longer commits: the numbers of the spec apply to every topic of the
// group, the partitions of the departed ranks come with their topic.
func frozenOf(topics []string, ids []int32, parts []tpart) map[tpart]bool {
	if len(ids)+len(parts) == 0 {
		return nil
	}
	out := make(map[tpart]bool, len(ids)*len(topics)+len(parts))
	for _, t := range topics {
		for _, id := range ids {
			out[tpart{t, id}] = true
		}
	}
	for _, p := range parts {
		out[p] = true
	}
	return out
}

// advances gives the last two instants at which the stream saw the position of a group move: its last
// round of commits (at), and the one before when the stream saw it (mu held). A group whose every
// partition is frozen moves nowhere.
func (c *Cluster) advances(g *group, at time.Time) (last, prev time.Time) {
	if g.behaviour == Stuck {
		return c.stuckAdvances(g)
	}
	if c.groupPartitions(g) == len(g.frozen) {
		return time.Time{}, time.Time{}
	}
	last = at
	if before := at.Add(-g.period()); !before.Before(laterOf(g.commitsFrom, c.offsets.started)) {
		prev = before
	}
	return last, prev
}

// commitDate is the date of the last commit of g on p that the stream saw, given the last round of the
// group (at, mu held): that round, except for a partition that g no longer commits, which the stream saw
// commit at the first round since it began and never again.
func (c *Cluster) commitDate(g *group, topic string, p *partition, at time.Time) time.Time {
	if !g.frozen[tpart{topic, p.id}] {
		return at
	}
	if !g.frozenAt.IsZero() { // a member that was lost: its partitions were committed until then
		if g.frozenAt.Before(at) {
			return g.frozenAt
		}
		return at
	}
	first := laterOf(g.commitsFrom, c.offsets.started)
	if r := first.Truncate(g.period()); r.Before(first) {
		first = r.Add(g.period())
	}
	if first.After(at) {
		return at
	}
	return first
}
