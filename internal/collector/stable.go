package collector

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"time"

	"koncierge/internal/source"
)

// A StableAsker source can read the last stable offset (the end that a consumer in read_committed reaches, before
// the first transaction still open) of the partitions named, by topic: those that did not answer are absent. In a
// cycle of the collection it leaves out the brokers that went silent (source.Kafka). A source that has none (the
// simulator) leaves a group that waits behind a transaction to be told stalled like any other.
type StableAsker interface {
	StableOffsetsOf(ctx context.Context, parts map[string][]int32) (map[string]map[int32]int64, error)
}

// A LeftAsker source can say whether a consumer in read_committed that stands at from has nothing to read up to end, the
// last stable offset (source.Kafka): the messages of a transaction aborted are never given to it, nor are the markers.
// sure is false when the question was not answered (a broker that is silent, an error, a delay, a stretch too long for one
// question): none is then false too, and the answer is not kept. Whatever the answer, nothing is to be read between from and
// to, and what is to be read, when there is something, is at to; a to under from says that the log was purged or cut back. A source that has none leaves a group behind an aborted
// transaction to be told stalled.
type LeftAsker interface {
	NothingLeft(ctx context.Context, topic string, partition int32, from, end int64) (to int64, none, sure bool)
}

// What is asked of a LeftAsker in a cycle: at most leftMax partitions, leftParallel at a time, leftBudget for all of them.
const (
	leftMax      = 20
	leftParallel = 4
	leftBudget   = 5 * time.Second
)

// leftMemo is what was answered for a partition: the position of the group and the last stable offset it was asked at,
// and whether there was nothing to read. The same question is not asked again while the position stands.
type leftMemo struct {
	commit, lso int64 // commit: where the group stood, or the start of a log purged past it
	none        bool
	// read is where the next reading starts: nothing is to be given between commit and it, and a transaction aborted stays
	// so. A long stretch is read once, a little at each cycle, and behind a producer that aborts again and again only what
	// was added is.
	read int64
	// at is when it was asked: the ones asked the longest ago come first. failed: the question got no answer; denied: it was
	// refused for lack of the right to read, and it is not asked again for deniedWait.
	failed, denied bool
	at             time.Time
}

// deniedWait is how long a partition whose reading is refused is left alone.
const deniedWait = 10 * time.Minute

// A LeftDenier asker can say that the last question on a partition was refused for lack of the right to read it.
type LeftDenier interface {
	LeftDenied(topic string, partition int32) bool
}

// deniedBy gives the asker the knowledge of the collector that the broker refused the reading of the newest message.
type deniedBy struct {
	LeftAsker
	c *Cluster
}

func (d deniedBy) LeftDenied(topic string, partition int32) bool {
	if d.c.NewestDenied(topic, partition) {
		return true
	}
	x, ok := d.LeftAsker.(LeftDenier)
	return ok && x.LeftDenied(topic, partition)
}

// stableMax bounds the partitions whose last stable offset a cycle reads: a group of tens of thousands of partitions
// that all stand still is not read in full, the smallest lags are (the partition that stands at the last stable offset of
// its partition has read all that can be read, its lag is the little that an open transaction holds).
const stableMax = 2000

// stableAhead is how long before the verdict "blocked" would keep a partition it is read: the last stable offset kept
// is only used from the next cycle, and a partition that the verdict keeps at the cycle that crosses its window would
// show blocked until then.
const stableAhead = time.Minute

// stableCandidates lists the partitions that the verdict "blocked" would keep without the last stable offset (laggingOf
// with it left out, and stalled: not moved for longer than the window of the group, not since the previous sample), one
// each when several groups lag on it, and says how many it left out of the bound. Those of the smallest lags come first,
// up to stableMax. The groups are those that the last cycles fed (c.lags, which this cycle has not yet): the
// reading is made before the id of the cluster is confirmed, and keeps nothing (readStable). The caller holds bufMu
// for reading, and gives the stream, taken before it. pos gives the position of the group of the smallest lag, for each
// of them.
func (c *Cluster) stableCandidates(topo *source.Topology, s *source.OffsetsSample, stream OffsetStream) (parts map[string][]int32, pos map[source.PartitionRef]int64, left int) {
	if topo == nil || s == nil {
		return nil, nil, 0
	}
	pairs := map[string][]pairTrack{}
	for key, tr := range c.lags {
		group, topic := splitPair(key)
		pairs[group] = append(pairs[group], pairTrack{topic, tr})
	}
	type cand struct {
		source.PartitionRef
		lag int64
	}
	best := map[source.PartitionRef]int64{}
	ahead := stableAhead.Milliseconds()
	for group, a := range c.groupsActivity(topo, s, stream, false) {
		g := topo.Group(group)
		if g == nil || a.Window <= 0 {
			continue
		}
		a.Window = max(1, a.Window-ahead)
		lagging := c.lagging(g, s, a.Window, false)
		if len(lagging) == 0 {
			continue
		}
		held := map[source.PartitionRef]bool{}
		topics := map[string]bool{}
		for _, st := range c.stallList(group, a, lagging, pairs[group]) {
			if st.Partition == nil {
				topics[st.Topic] = true // from the captures the unit is the topic
			} else {
				held[source.PartitionRef{Topic: st.Topic, Partition: *st.Partition}] = true
			}
		}
		for _, ref := range lagging {
			if !held[ref] && !topics[ref.Topic] {
				continue
			}
			lag := s.End[ref.Topic][ref.Partition] - s.Commits[g.Name][ref.Topic][ref.Partition]
			if was, ok := best[ref]; !ok || lag < was {
				best[ref] = lag
			}
		}
	}
	all := make([]cand, 0, len(best))
	for ref, lag := range best {
		all = append(all, cand{ref, lag})
	}
	slices.SortFunc(all, func(a, b cand) int {
		return cmp.Or(cmp.Compare(a.lag, b.lag), cmp.Compare(a.Topic, b.Topic), cmp.Compare(a.Partition, b.Partition))
	})
	left = max(0, len(all)-stableMax)
	out := map[string][]int32{}
	pos = map[source.PartitionRef]int64{}
	for _, a := range all[:len(all)-left] {
		out[a.Topic] = append(out[a.Topic], a.Partition)
		pos[a.PartitionRef] = s.End[a.Topic][a.Partition] - a.lag
	}
	return out, pos, left
}

// readStable reads, in the cycle of the offsets, the last stable offset of the partitions that a group seems to leave
// still (stableCandidates), for laggingOf: a position that stands at it has read all that can be read, the rest of the
// lag is held by an open transaction and no one is blocked by it. A position below it may be that of a group that has
// read all there is to read behind a transaction aborted, whose messages and marker nothing gives: askLeft asks it, and
// a partition with nothing to read is given a last stable offset one above the position, as if the group stood at it.
// It keeps nothing: the caller gives the result to keepStable once the id of the cluster, read after this reading, is
// confirmed (admit), as for every reading. A read that fails gives nothing: the partitions are judged as if there were
// no transaction, which is the prudence of before. The candidates are chosen under bufMu, the read holds no lock. ok is
// false for a source that cannot read it.
func (c *Cluster) readStable(ctx context.Context, topo *source.Topology, s *source.OffsetsSample) (got map[string]map[int32]int64, left int, asked map[source.PartitionRef]leftMemo, ok bool) {
	asker, ok := c.src.(StableAsker)
	if !ok {
		return nil, 0, nil, false
	}
	stream := c.OffsetStream()
	c.bufMu.RLock()
	parts, pos, left := c.stableCandidates(topo, s, stream)
	prev := c.leftAsked // replaced, never changed: read without the lock
	c.bufMu.RUnlock()
	if len(parts) > 0 {
		var err error
		if got, err = asker.StableOffsetsOf(ctx, parts); err != nil {
			c.log.Debug("last stable offsets not read", "err", err)
			got = nil
		}
	}
	if la, ok2 := c.src.(LeftAsker); ok2 {
		asked = askLeft(ctx, deniedBy{la, c}, s, got, pos, prev)
	}
	return got, left, asked, true
}

// askLeft asks the partitions whose position stands below the last stable offset minus one (got) whether there is
// something to read there, leftMax of them, leftParallel at a time, leftBudget for all: those never asked first, then the
// ones asked the longest ago, the smallest lags first. A partition with nothing to read has its last stable offset in got
// put at its position plus one. It gives what is to be kept: the answers, and those of prev that hold still (the group is
// not past what was read, and for a yes the last stable offset is the same). What is known of a partition that a cycle does
// not ask, or whose last stable offset did not come, holds until its turn: what was read is not read again.
func askLeft(ctx context.Context, la LeftAsker, s *source.OffsetsSample, got map[string]map[int32]int64, pos map[source.PartitionRef]int64, prev map[source.PartitionRef]leftMemo) map[source.PartitionRef]leftMemo {
	memo := map[source.PartitionRef]leftMemo{}
	hold := func(ref source.PartitionRef, p int64) {
		if m, ok := prev[ref]; ok {
			memo[ref] = m
			if _, read := got[ref.Topic][ref.Partition]; read && m.none {
				got[ref.Topic][ref.Partition] = p + 1
			}
		}
	}
	type ask struct {
		source.PartitionRef
		pos, from, lso, lag int64 // pos: where the group stands; from: where what is left starts, the first position that exists
		read                int64 // where the reading starts: from, or further when nothing is left up to there
		at                  time.Time
	}
	var todo []ask
	now := time.Now()
	for ref, p := range pos {
		lso, ok := got[ref.Topic][ref.Partition]
		if !ok {
			hold(ref, p)
			continue
		}
		if p >= lso-1 {
			continue
		}
		// Under the start of the log the messages are purged: the first position that exists is where a consumer would begin.
		from := max(p, s.Start[ref.Topic][ref.Partition])
		if from >= lso-1 {
			got[ref.Topic][ref.Partition] = p + 1 // all that is left is purged: nothing to read, and nothing to ask
			continue
		}
		a := ask{ref, p, from, lso, s.End[ref.Topic][ref.Partition] - p, from, time.Time{}}
		// Of a position out of what was read, or of a log cut back under it (or under the message found, at read), nothing is
		// known any more.
		if m, ok := prev[ref]; ok && m.commit <= from && from <= m.read && (m.read < lso || m.read == lso && (m.none || m.failed)) {
			if m.denied && now.Sub(m.at) < deniedWait || !m.failed && (!m.none || m.lso == lso) {
				hold(ref, p) // left alone, or still good
				continue
			}
			a.read, a.at = m.read, m.at
		}
		todo = append(todo, a)
	}
	slices.SortFunc(todo, func(a, b ask) int {
		return cmp.Or(a.at.Compare(b.at), cmp.Compare(a.lag, b.lag), cmp.Compare(a.Topic, b.Topic), cmp.Compare(a.Partition, b.Partition))
	})
	wait := func(a ask) { // its turn comes at another cycle
		if !a.at.IsZero() {
			hold(a.PartitionRef, a.pos)
		}
	}
	for _, a := range todo[min(len(todo), leftMax):] {
		wait(a)
	}
	todo = todo[:min(len(todo), leftMax)]
	denier, _ := la.(LeftDenier)
	ctx, cancel := context.WithTimeout(ctx, leftBudget)
	defer cancel()
	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		gate = make(chan struct{}, leftParallel)
	)
	for _, a := range todo {
		wg.Add(1)
		gate <- struct{}{}
		go func() {
			defer func() { <-gate; wg.Done() }()
			if ctx.Err() != nil { // the time of the cycle was spent before its turn
				mu.Lock()
				defer mu.Unlock()
				wait(a)
				return
			}
			to, none, sure := la.NothingLeft(ctx, a.Topic, a.Partition, a.read, a.lso)
			if to < a.read { // the log does not hold a.read any more: cut back under what was read, it is asked from the position again
				to, none, sure = a.from, false, sure && a.read == a.from
			}
			mu.Lock()
			defer mu.Unlock()
			if !sure {
				// asked again at the next cycle, after the partitions asked before it
				memo[a.PartitionRef] = leftMemo{commit: a.from, lso: a.lso, read: to, failed: true, at: now, denied: denier != nil && denier.LeftDenied(a.Topic, a.Partition)}
				return
			}
			memo[a.PartitionRef] = leftMemo{commit: a.from, lso: a.lso, none: none, read: to, at: now}
			if none {
				got[a.Topic][a.Partition] = a.pos + 1
			}
		}()
	}
	wg.Wait()
	return memo
}

// keepStable keeps what readStable read, for laggingOf, and what askLeft kept; what the last cycle kept is replaced, not
// completed. left is how many partitions the bound left out (noteStableLeft).
func (c *Cluster) keepStable(got map[string]map[int32]int64, left int, asked map[source.PartitionRef]leftMemo) {
	c.bufMu.Lock()
	c.stable, c.leftAsked = got, asked
	c.bufMu.Unlock()
	c.noteStableLeft(left)
}

// noteStableLeft says, when it changes, how many partitions that the verdict would keep were left out of the reading of
// the last stable offset by its bound; the health of the collection carries it. Called by the offsets cycle alone.
func (c *Cluster) noteStableLeft(left int) {
	c.mu.Lock()
	was := c.health.StableLeftOut
	c.health.StableLeftOut = left
	c.mu.Unlock()
	if left != was {
		c.log.Info("last stable offsets: partitions left out of the reading", "left", left, "was", was, "bound", stableMax)
	}
}
