package diag

import (
	"slices"

	"koncierge/internal/source"
)

// ReplicaChanges lists, for each broker, the replicas it holds in now and did not in old (arrived) and those it held in old
// and no longer does (gone), a deleted topic's included. It is the one place that tells what came to a broker and what left
// it between two readings: the tab Replicas of a broker and the projection of its disk both read it.
func ReplicaChanges(old, now *source.Topology) (arrived, gone map[int32][]source.PartitionRef) {
	arrived, gone = map[int32][]source.PartitionRef{}, map[int32][]source.PartitionRef{}
	if old == nil || now == nil {
		return arrived, gone
	}
	held := func(t *source.Topology) map[source.PartitionRef][]int32 {
		out := map[source.PartitionRef][]int32{}
		for i := range t.Topics {
			for _, p := range t.Topics[i].Partitions {
				out[source.PartitionRef{Topic: t.Topics[i].Name, Partition: p.ID}] = p.Replicas
			}
		}
		return out
	}
	was, is := held(old), held(now)
	diff := func(from, against map[source.PartitionRef][]int32, into map[int32][]source.PartitionRef) {
		for ref, brokers := range from {
			for _, b := range brokers {
				if !slices.Contains(against[ref], b) {
					into[b] = append(into[b], ref)
				}
			}
		}
	}
	diff(is, was, arrived)
	diff(was, is, gone)
	return arrived, gone
}

// CopyShare is what a disk took by copy (arrived) and lost at once (gone) in a day, bytes, as a share of its size: positive
// when more came than left. Zero for a disk of unknown size.
func CopyShare(arrived, gone, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return float64(arrived-gone) / float64(total)
}
