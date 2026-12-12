package moves

import (
	"slices"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// Copied says how many bytes a job has copied: those of its done partitions, and, for each partition in progress, the sizes
// that the last reading of the sizes gave to the replicas that arrive (those of After that Before has not), bounded by the
// bytes the partition has to copy (a replica may be taken for more than planned: the copy goes on while the log grows, and
// compaction or retention may cut it). byPartition has the figure of each partition in progress; known says that some size was
// read at all: when none was (a broker that does not tell, a reading never made), the copied bytes of the partitions in progress
// are not known, and only the done ones count.
func Copied(done int64, moving []store.MoveItem, sizes []source.ReplicaSize) (total int64, byPartition map[source.PartitionRef]int64, known bool) {
	type key struct {
		ref    source.PartitionRef
		broker int32
	}
	want := map[key]bool{}
	byPartition = make(map[source.PartitionRef]int64, len(moving))
	for _, it := range moving {
		byPartition[refOf(it)] = 0
		for _, id := range it.After {
			if !slices.Contains(it.Before, id) {
				want[key{refOf(it), id}] = true
			}
		}
	}
	got := map[source.PartitionRef]int64{}
	for _, s := range sizes {
		ref := source.PartitionRef{Topic: s.Topic, Partition: s.Partition}
		if want[key{ref, s.Broker}] {
			got[ref] += max(0, s.Size)
		}
	}
	total = done
	for _, it := range moving {
		ref := refOf(it)
		c := min(got[ref], max(0, it.Bytes))
		byPartition[ref] = c
		total += c
	}
	return total, byPartition, len(sizes) > 0
}

// Receivers lists, sorted, the brokers that receive a replica of a partition in progress: the throttle of a broker is what
// limits the copy it takes in.
func Receivers(moving []store.MoveItem) []int32 {
	seen := map[int32]bool{}
	for _, it := range moving {
		for _, id := range it.After {
			if !slices.Contains(it.Before, id) {
				seen[id] = true
			}
		}
	}
	out := make([]int32, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}
