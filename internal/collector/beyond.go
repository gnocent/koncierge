package collector

import (
	"cmp"
	"slices"
	"sync"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// A commit above the end of the log is accepted by Kafka (essai E3 of the v16): a group can stand past
// the end, and its lag, end minus commit, then says zero as if it had read everything. It is told
// (event offset_beyond_end, beyond_end of the position, Activity.BeyondEnd) only when it is confirmed,
// because a capture reads the end offsets before the commits (source.Kafka.Offsets): a group up to
// date on a topic that is written to commits above the end it was read at, at almost every sample,
// with the production of the seconds in between.
//
// The commit of a partition is past its end when the commit of the sample before is above the end read
// at this sample, which was read later than that commit was written (an end never goes down), and when
// the commit of this sample is still above that end. A group up to date is under the end of the next
// sample, one at the end plus a thousand is not.

// beyondState is what a sample says of a partition.
type beyondState int

const (
	// beyondNot: not past the end, or not proved.
	beyondNot beyondState = iota
	// beyondYes: confirmed past the end.
	beyondYes
	// beyondUnknown: the sample (or the one before) does not hold the commit or the end of the partition:
	// it says nothing, the state of the partition stands.
	beyondUnknown
)

// beyondOf says whether the commit of a partition of a group stands past its end, and by how many offsets,
// from two successive samples of the offsets.
func beyondOf(prev, cur *source.OffsetsSample, group, topic string, p int32) (int64, beyondState) {
	v, ok := cur.Commits[group][topic][p]
	if !ok {
		return 0, beyondUnknown
	}
	end, ok := cur.End[topic][p]
	if !ok {
		return 0, beyondUnknown
	}
	if v <= end {
		return 0, beyondNot
	}
	old, ok := prev.Commits[group][topic][p]
	if !ok {
		return 0, beyondUnknown
	}
	// An end that went down is a topic deleted and created again: what the group committed to the old
	// one stands for nothing against the new one, and the proof (an end never goes down) is void.
	if before, ok := prev.End[topic][p]; ok && end < before {
		return 0, beyondNot
	}
	if old > end {
		return v - end, beyondYes
	}
	return 0, beyondNot
}

type beyondKey struct {
	group, topic string
	partition    int32
}

// beyondTrail is what the collector remembers to tell the positions past the end. Own lock: the
// samples feed it from one cycle, the captures take from it in another, the readers count in it.
type beyondTrail struct {
	mu sync.Mutex
	// in are the partitions confirmed past their end, and per group how many.
	in     map[beyondKey]bool
	groups map[string]int
	// staged are the groups that entered the state, waiting for a capture to write them.
	staged []store.BeyondEnd
}

// count is the number of partitions of the group confirmed past their end.
func (b *beyondTrail) count(group string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.groups[group]
}

// beyondSample judges every partition committed in a sample against the one before, and stages one
// event for each group that has partitions entering the state. A partition that the sample does not
// say (group in error, partial answer) keeps the state it had, so that a missed answer does not tell
// the same entry twice; a commit that is gone (group or topic deleted) leaves it, unless the list of the
// groups is incomplete (groupsIncomplete): a group absent may still exist, and it keeps its state.
func (c *Cluster) beyondSample(prev, cur *source.OffsetsSample, groupsIncomplete bool) {
	if prev == nil || cur == nil {
		return
	}
	b := &c.bey
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.in == nil {
		b.in = map[beyondKey]bool{}
	}
	at, from := cmp.Or(cur.Done, cur.At), cmp.Or(prev.Done, prev.At)
	seen := map[beyondKey]bool{}
	for k := range b.in {
		if _, failed := cur.GroupErrors[k.group]; failed {
			seen[k] = true // the group was not read: the state stands
		}
	}
	for group, topics := range cur.Commits {
		var entered []store.BeyondPartition
		for topic, ps := range topics {
			for p, v := range ps {
				k := beyondKey{group, topic, p}
				seen[k] = true
				switch _, st := beyondOf(prev, cur, group, topic, p); st {
				case beyondYes:
					if !b.in[k] {
						b.in[k] = true
						entered = append(entered, store.BeyondPartition{Topic: topic, Partition: p, Commit: v, End: cur.End[topic][p]})
					}
				case beyondNot:
					delete(b.in, k)
				}
			}
		}
		if len(entered) > 0 {
			slices.SortFunc(entered, func(x, y store.BeyondPartition) int {
				return cmp.Or(cmp.Compare(x.Topic, y.Topic), cmp.Compare(x.Partition, y.Partition))
			})
			b.staged = append(b.staged, store.BeyondEnd{At: at, FromMs: from, Group: group, Partitions: entered})
		}
	}
	for k := range b.in {
		if !seen[k] && !groupsIncomplete {
			delete(b.in, k)
		}
	}
	b.groups = make(map[string]int, len(b.groups))
	for k := range b.in {
		b.groups[k.group]++
	}
}

// beyondFor gives the groups that entered the state since the last capture, and the function that takes
// them for good once the capture is stored.
func (c *Cluster) beyondFor() ([]store.BeyondEnd, func()) {
	b := &c.bey
	b.mu.Lock()
	taken := slices.Clone(b.staged)
	b.mu.Unlock()
	return taken, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.staged = slices.Delete(b.staged, 0, min(len(taken), len(b.staged)))
	}
}
