package collector

import (
	"cmp"
	"slices"

	"koncierge/internal/diag"
	"koncierge/internal/offsetstream"
	"koncierge/internal/source"
)

// maxStalled bounds the list of Stalled: a group of tens of thousands of partitions may have them
// all stuck, and the page tells how many there are.
const maxStalled = 1000

// advanceReader is a stream that tells the date of the last advance of each partition of a group;
// *offsetstream.Stream and the simulated one do.
type advanceReader interface {
	Advances(group string) ([]offsetstream.PartitionAdvance, bool)
}

// laggingOf lists the partitions of a group that lag and that someone reads, the ones to tell stalled
// when they do not move: for a group that assigns its partitions itself, every partition it holds a
// position on; for a coordinated one, those assigned to its members only (a lag on a partition that
// nobody holds is a lag, not a freeze). A partition whose position or whose end is not known has no
// lag to tell.
//
// A lag read once is no proof that the group does not read: a partition that is little fed lags for a
// cycle each time a message comes, and its position is as old as the gap between two messages. Only a
// partition whose oldest message not read is older than the window of the group (the marks of the ends
// date it, see marks.behind) is listed; one without marks, which no end was read of, has no date to
// prove it. And a lag of one message is no proof either: a client of a transactional topic commits
// the last message plus one and stops before the marker that closes the transaction, so it never
// goes: it is left out, which leaves a group that stops with a single message to read unseen. A position that stands at
// the last stable offset of its partition (stable.go) has read all that can be read: a transaction left open holds the
// rest, and the group is not blocked by it; so does one behind a transaction aborted that Kafka says has nothing left to
// read (stable.go, askLeft).
// The caller holds bufMu.
func (c *Cluster) laggingOf(g *source.Group, off *source.OffsetsSample, window int64) []source.PartitionRef {
	return c.lagging(g, off, window, true)
}

// lagging is laggingOf; withStable leaves out the partitions whose position stands at the last stable offset kept
// (the choice of the partitions to read it of must not depend on what it read the cycle before).
func (c *Cluster) lagging(g *source.Group, off *source.OffsetsSample, window int64, withStable bool) []source.PartitionRef {
	if g == nil || off == nil {
		return nil
	}
	read, done := off.At, cmp.Or(off.Done, off.At)
	var out []source.PartitionRef
	behind := func(topic string, p int32) {
		commit, ok := off.Commits[g.Name][topic][p]
		if !ok {
			return
		}
		end, ok := off.End[topic][p]
		if !ok || end-commit < 2 {
			return
		}
		if lso, ok := c.stable[topic][p]; withStable && ok && commit >= lso-1 {
			// At the last stable offset: what lies beyond is an open transaction, which nothing can read. One offset below
			// it is where a client that commits the offset after its last message stands (franz-go, librdkafka): the
			// record at that offset is usually the marker that closes the transaction before the open one, but it may be a
			// real message (a producer that is not transactional, transactions interleaved): then it is a lag of 1 that
			// is not judged, the same class as the lag of 1 left out above. A client stopped behind a transaction aborted
			// of N messages stands N+1 below the last stable offset: readStable asks Kafka whether anything is left to read from
			// its position (askLeft), and a yes moves the last stable offset kept to one above it, so that it is covered too.
			return
		}
		tm := c.ends[topic]
		if tm == nil {
			return
		}
		if m := tm.parts[p]; len(m) > 0 {
			if lo, _, _ := m.behind(commit, read, done); lo > window {
				out = append(out, source.PartitionRef{Topic: topic, Partition: p})
			}
		}
	}
	if diag.CoordinationOf(*g) == diag.CoordManual {
		for topic, parts := range off.Commits[g.Name] {
			for p := range parts {
				behind(topic, p)
			}
		}
		return out
	}
	for _, m := range g.Members {
		for topic, parts := range m.Assigned {
			for _, p := range parts {
				behind(topic, p)
			}
		}
	}
	return out
}

// Stalled says what a group, whose commits are judged (a), reads and no longer moves: the stop that
// the activity of the group may hide while it commits the same offset again, or goes on with others.
// Nothing is said before two advances of the group were seen (the judgement is unknown: Koncierge
// just began to watch, or the positions were just written by it), and live only.
//
// From the stream the unit is the partition: the ones that lag (lagging) and whose position did not
// advance for longer than the window of the group, or that the stream saw no advance of since it began
// to watch (its start, or the last write of Koncierge), counted as not moved since then once it is
// watched for longer than the window. From the captures the unit is the topic, the pair that lagTrack
// follows: one that lags and whose position did not move forward for longer than the window, since it
// began to be watched when none did; with lagging given, only the topics of those partitions (nil: all
// those that lag). The oldest come first, up to maxStalled; total counts them all.
func (c *Cluster) Stalled(group string, a diag.Activity, lagging []source.PartitionRef) (list []diag.Stall, total int) {
	if a.State == diag.ActivityUnknown || a.Window <= 0 {
		return nil, 0
	}
	now := c.clk.Now().UnixMilli()
	if a.Source == diag.SourceStream {
		list = c.stalledOnStream(group, a.Window, now, lagging)
	} else {
		c.bufMu.RLock()
		list = c.stalledOnCaptures(c.pairsOf(group), a.Window, now, lagging)
		c.bufMu.RUnlock()
	}
	return sortStalled(list)
}

// pairTrack is the follow-up of a group on one topic.
type pairTrack struct {
	topic string
	tr    *lagTrack
}

// pairsOf lists the topics that a group is followed on: a pass over every pair of the cluster, for a
// caller that asks for one group (groupsActivity makes the list of all the groups in one pass). The
// caller holds bufMu.
func (c *Cluster) pairsOf(group string) []pairTrack {
	var out []pairTrack
	for key, tr := range c.lags {
		if g, topic := splitPair(key); g == group {
			out = append(out, pairTrack{topic, tr})
		}
	}
	return out
}

// stalled is Stalled for a caller that holds bufMu and has the partitions that lag, nothing to tell when
// there is none, and the topics that the group is followed on.
func (c *Cluster) stalled(group string, a diag.Activity, lagging []source.PartitionRef, pairs []pairTrack) (list []diag.Stall, total int) {
	if len(lagging) == 0 {
		return nil, 0
	}
	return sortStalled(c.stallList(group, a, lagging, pairs))
}

// stallList is the partitions (or topics) that Stalled says, in no order and with no bound, for a caller that holds
// bufMu: stalled and the choice of the partitions whose last stable offset is read (stableCandidates).
func (c *Cluster) stallList(group string, a diag.Activity, lagging []source.PartitionRef, pairs []pairTrack) []diag.Stall {
	if a.State == diag.ActivityUnknown || a.Window <= 0 {
		return nil
	}
	now := c.clk.Now().UnixMilli()
	if a.Source == diag.SourceStream {
		return c.stalledOnStream(group, a.Window, now, lagging)
	}
	return c.stalledOnCaptures(pairs, a.Window, now, lagging)
}

func sortStalled(list []diag.Stall) ([]diag.Stall, int) {
	slices.SortFunc(list, func(x, y diag.Stall) int {
		if d := cmp.Compare(x.Since, y.Since); d != 0 {
			return d
		}
		if d := cmp.Compare(x.Topic, y.Topic); d != 0 {
			return d
		}
		return cmp.Compare(stallPartition(x), stallPartition(y))
	})
	total := len(list)
	return list[:min(total, maxStalled)], total
}

func stallPartition(s diag.Stall) int32 {
	if s.Partition == nil {
		return -1
	}
	return *s.Partition
}

// liveStream gives the stream when it can be trusted for the offsets: live and not at its ceiling.
func (c *Cluster) liveStream() (OffsetStream, offsetstream.Status) {
	s := c.OffsetStream()
	if s == nil {
		return nil, offsetstream.Status{}
	}
	st := s.Status()
	if st.State != offsetstream.Live || st.Capped {
		return nil, st
	}
	return s, st
}

// PartitionAdvances gives, by partition, when the position of a group last moved forward (Unix ms), as
// the stream saw it; nil without a live stream that holds the group. A partition absent was not seen to
// move since the stream began to watch.
func (c *Cluster) PartitionAdvances(group string) map[source.PartitionRef]int64 {
	s, _ := c.liveStream()
	ar, ok := s.(advanceReader)
	if !ok {
		return nil
	}
	advs, held := ar.Advances(group)
	if !held {
		return nil
	}
	out := make(map[source.PartitionRef]int64, len(advs))
	for _, a := range advs {
		out[source.PartitionRef{Topic: a.Topic, Partition: a.Partition}] = msOf(a.At)
	}
	return out
}

func (c *Cluster) stalledOnStream(group string, window, now int64, lagging []source.PartitionRef) []diag.Stall {
	s, st := c.liveStream()
	if s == nil {
		return nil
	}
	began := st.StartedAt
	if st.UncappedAt.After(began) {
		began = st.UncappedAt
	}
	if gi, held := s.Group(group); held && gi.AdvancesSince.After(began) {
		began = gi.AdvancesSince // the positions were written by Koncierge: nothing is known of before
	}
	at := map[source.PartitionRef]int64{}
	if ar, ok := s.(advanceReader); ok {
		advs, held := ar.Advances(group)
		if !held {
			return nil
		}
		for _, a := range advs {
			at[source.PartitionRef{Topic: a.Topic, Partition: a.Partition}] = msOf(a.At)
		}
	} else if commits, ok := s.Commits(group); ok {
		// A stream that does not tell the advances (a test double): the date of the last commit.
		for _, pc := range commits {
			at[source.PartitionRef{Topic: pc.Topic, Partition: pc.Partition}] = msOf(pc.At)
		}
	}
	var out []diag.Stall
	for _, p := range lagging {
		part := p.Partition
		if last, ok := at[p]; ok {
			if now-last > window {
				out = append(out, diag.Stall{Topic: p.Topic, Partition: &part, Since: last})
			}
		} else if now-began.UnixMilli() > window {
			out = append(out, diag.Stall{Topic: p.Topic, Partition: &part, Since: began.UnixMilli(), NoCommit: true})
		}
	}
	return out
}

// stalledOnCaptures: the caller holds bufMu.
func (c *Cluster) stalledOnCaptures(pairs []pairTrack, window, now int64, lagging []source.PartitionRef) []diag.Stall {
	var topics map[string]bool
	if lagging != nil {
		topics = make(map[string]bool, len(lagging))
		for _, p := range lagging {
			topics[p.Topic] = true
		}
	}
	var out []diag.Stall
	for _, pt := range pairs {
		topic, tr := pt.topic, pt.tr
		if tr.lag <= 0 || (topics != nil && !topics[topic]) {
			continue
		}
		since, none := tr.adv.Last, false
		if since == 0 {
			since, none = tr.watch, true
		}
		if now-since > window {
			out = append(out, diag.Stall{Topic: topic, Since: since, NoCommit: none})
		}
	}
	return out
}
