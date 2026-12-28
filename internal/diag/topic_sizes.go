package diag

import (
	"runtime"
	"slices"
	"sync"
	"weak"

	"koncierge/internal/source"
)

// SizeState says how far the size of a topic can be trusted.
type SizeState string

const (
	// SizeWhole: every replica of the topic gave its size at the last reading.
	SizeWhole SizeState = "whole"
	// SizeKept: a replica sits on a broker that did not answer (its last size is kept) or on a partition that is offline;
	// the size is the last one known, not a fresh one.
	SizeKept SizeState = "kept"
	// SizeMissing: a replica has no size at all (broker never read, failed log directory): Bytes is a floor.
	SizeMissing SizeState = "missing"
)

// Size is what the replicas of one topic hold: Bytes added up over Copies replicas read.
type Size struct {
	Bytes  int64
	Copies int
	State  SizeState
}

// Partial says that Bytes is not the whole size of the topic, or not a fresh one.
func (s Size) Partial() bool { return s.State != SizeWhole }

// sizesKey is the identity of the data a table of sizes was made of: the replica sizes and the topics of one reading, and what
// says which sizes are missing or kept. It does not keep the reading alive.
type sizesKey struct {
	first                weak.Pointer[source.ReplicaSize]
	topics               weak.Pointer[source.Topic]
	n, kept, gaps, topos int
	at                   int64
}

// topicSizes keeps computeTopicSizes by reading (sizesKey -> map[string]Size): it walks every replica, and the lists of every
// cluster ask it again over the same reading. An entry goes away with its topology.
var topicSizes sync.Map

// TopicSizes is the one sum of the replicas of each topic, read by every screen that tells the size of a topic. It is
// nil when no size was read; otherwise it holds every topic of the topology, an empty one with 0 bytes and the state
// whole. The map is shared: do not write in it.
func TopicSizes(t *source.Topology) map[string]Size {
	if t == nil || len(t.ReplicaSizes) == 0 {
		return nil
	}
	k := sizesKey{first: weak.Make(&t.ReplicaSizes[0]), n: len(t.ReplicaSizes), kept: len(t.LogDirsKept), gaps: len(t.SizeGaps),
		topos: len(t.Topics), at: t.LogDirsAt}
	if len(t.Topics) > 0 {
		k.topics = weak.Make(&t.Topics[0])
	}
	if out, ok := topicSizes.Load(k); ok {
		return out.(map[string]Size)
	}
	out := computeTopicSizes(t)
	if _, loaded := topicSizes.LoadOrStore(k, out); !loaded {
		runtime.AddCleanup(t, func(k sizesKey) { topicSizes.Delete(k) }, k)
	}
	return out
}

func computeTopicSizes(t *source.Topology) map[string]Size {
	type replica struct {
		topic     string
		partition int32
		broker    int32
	}
	read := make(map[replica]bool, len(t.ReplicaSizes))
	out := make(map[string]Size, len(t.Topics))
	parts := partitionIndex(t)
	for i := range t.ReplicaSizes {
		s := &t.ReplicaSizes[i]
		if !countedCopy(parts[source.PartitionRef{Topic: s.Topic, Partition: s.Partition}], s.Broker) {
			continue
		}
		read[replica{s.Topic, s.Partition, s.Broker}] = true
		z := out[s.Topic]
		z.Bytes += s.Size
		z.Copies++
		out[s.Topic] = z
	}
	silent := make(map[int32]bool, len(t.LogDirsKept))
	for _, b := range t.LogDirsKept {
		silent[b] = true
	}
	gaps := make(map[string]bool, len(t.SizeGaps))
	for _, n := range t.SizeGaps {
		gaps[n] = true
	}
	for i := range t.Topics {
		tp := &t.Topics[i]
		z := out[tp.Name]
		z.State = SizeWhole
		for _, p := range tp.Partitions {
			if len(p.Offline) > 0 {
				z.State = SizeKept
			}
			for _, b := range p.Replicas {
				if silent[b] {
					z.State = SizeKept
				}
			}
		}
		missing := gaps[tp.Name]
		for _, p := range tp.Partitions {
			for _, b := range p.Replicas {
				if !read[replica{tp.Name, p.ID, b}] && !slices.Contains(p.Adding, b) {
					missing = true
				}
			}
		}
		if missing {
			z.State = SizeMissing
		}
		out[tp.Name] = z
	}
	for n, z := range out { // sizes of a topic that the topology does not list (deleted since): what they say, nothing more
		if z.State == "" {
			z.State = SizeWhole
			out[n] = z
		}
	}
	return out
}

// partitionIndex finds a partition of the topology by its reference.
func partitionIndex(t *source.Topology) map[source.PartitionRef]*source.Partition {
	out := make(map[source.PartitionRef]*source.Partition, len(t.ReplicaSizes)/2+1)
	for i := range t.Topics {
		tp := &t.Topics[i]
		for j := range tp.Partitions {
			out[source.PartitionRef{Topic: tp.Name, Partition: tp.Partitions[j].ID}] = &tp.Partitions[j]
		}
	}
	return out
}

// countedCopy tells whether a copy that the directories show counts in a size: not one on its way, which holds part of
// the data, and not one that the partition no longer has, which a move that ended between two readings leaves beside
// the new one. A partition that the topology does not list keeps what its lines say.
func countedCopy(p *source.Partition, broker int32) bool {
	if p == nil {
		return true
	}
	return slices.Contains(p.Replicas, broker) && !slices.Contains(p.Adding, broker)
}

// topicPartitions indexes the partitions of one topic by their number.
func topicPartitions(t *source.Topology, topic string) map[int32]*source.Partition {
	out := map[int32]*source.Partition{}
	if tp := t.Topic(topic); tp != nil {
		for i := range tp.Partitions {
			out[tp.Partitions[i].ID] = &tp.Partitions[i]
		}
	}
	return out
}

// PartitionCopySizes is the size of one copy of each partition of a topic: its biggest copy, without those on their way.
func PartitionCopySizes(t *source.Topology, topic string) map[int32]int64 {
	parts := topicPartitions(t, topic)
	out := map[int32]int64{}
	for _, rs := range t.ReplicaSizes {
		if rs.Topic == topic && countedCopy(parts[rs.Partition], rs.Broker) {
			out[rs.Partition] = max(out[rs.Partition], rs.Size)
		}
	}
	return out
}

// PartitionSizes is the size of each partition of a topic, its copies added up, without those on their way: what the
// detail of a topic shows, from the same copies as TopicSizes.
func PartitionSizes(t *source.Topology, topic string) map[int32]int64 {
	parts := topicPartitions(t, topic)
	out := map[int32]int64{}
	for _, rs := range t.ReplicaSizes {
		if rs.Topic == topic && countedCopy(parts[rs.Partition], rs.Broker) {
			out[rs.Partition] += rs.Size
		}
	}
	return out
}

// AllPartitionSizes is PartitionSizes for every partition at once, in one pass over the copies.
func AllPartitionSizes(t *source.Topology) map[source.PartitionRef]int64 {
	parts := partitionIndex(t)
	out := make(map[source.PartitionRef]int64, len(parts))
	for _, rs := range t.ReplicaSizes {
		ref := source.PartitionRef{Topic: rs.Topic, Partition: rs.Partition}
		if countedCopy(parts[ref], rs.Broker) {
			out[ref] += rs.Size
		}
	}
	return out
}
