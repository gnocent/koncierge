package collector

import (
	"cmp"
	"context"
	"slices"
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
// for reading, and gives the stream, taken before it.
func (c *Cluster) stableCandidates(topo *source.Topology, s *source.OffsetsSample, stream OffsetStream) (parts map[string][]int32, left int) {
	if topo == nil || s == nil {
		return nil, 0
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
	for _, a := range all[:len(all)-left] {
		out[a.Topic] = append(out[a.Topic], a.Partition)
	}
	return out, left
}

// readStable reads, in the cycle of the offsets, the last stable offset of the partitions that a group seems to leave
// still (stableCandidates), for laggingOf: a position that stands at it has read all that can be read, the rest of the
// lag is held by an open transaction and no one is blocked by it. It keeps nothing: the caller gives the result to
// keepStable once the id of the cluster, read after this reading, is confirmed (admit), as for every reading. A read that
// fails gives nothing: the partitions are judged as if there were no transaction, which is the prudence of before. The
// candidates are chosen under bufMu, the read holds no lock. ok is false for a source that cannot read it.
func (c *Cluster) readStable(ctx context.Context, topo *source.Topology, s *source.OffsetsSample) (got map[string]map[int32]int64, left int, ok bool) {
	asker, ok := c.src.(StableAsker)
	if !ok {
		return nil, 0, false
	}
	stream := c.OffsetStream()
	c.bufMu.RLock()
	parts, left := c.stableCandidates(topo, s, stream)
	c.bufMu.RUnlock()
	if len(parts) > 0 {
		var err error
		if got, err = asker.StableOffsetsOf(ctx, parts); err != nil {
			c.log.Debug("last stable offsets not read", "err", err)
			got = nil
		}
	}
	return got, left, true
}

// keepStable keeps what readStable read, for laggingOf; what the last cycle kept is replaced, not completed. left is
// how many partitions the bound left out (noteStableLeft).
func (c *Cluster) keepStable(got map[string]map[int32]int64, left int) {
	c.bufMu.Lock()
	c.stable = got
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
