package moves

import (
	"slices"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// Copied says how many bytes a job has copied: those of its done partitions, and, for each partition in progress, the sizes
// that the last reading of the sizes gave to the replicas that arrive (those of After that Before has not), bounded by the
// bytes the partition has to copy (a replica may be taken for more than planned: the copy goes on while the log grows, and
// compaction or retention may cut it). byPartition has the figure of each partition in progress of which every arriving broker
// was read (a replica it does not list yet has nothing), and no entry for the others, whose copied bytes are not known: total is
// then only a minimum. known says that some size was read at all: when none was (a broker that does not tell, a reading never
// made), only the done partitions count.
func Copied(done int64, moving []store.MoveItem, sizes []source.ReplicaSize) (total int64, byPartition map[source.PartitionRef]int64, known bool) {
	type key struct {
		ref    source.PartitionRef
		broker int32
	}
	want := map[key]bool{}
	byPartition = make(map[source.PartitionRef]int64, len(moving))
	for _, it := range moving {
		for _, id := range it.After {
			if !slices.Contains(it.Before, id) {
				want[key{refOf(it), id}] = true
			}
		}
	}
	got := map[source.PartitionRef]int64{}
	unread := Unread(moving, sizes)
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
		if !slices.ContainsFunc(arriving(it), func(id int32) bool { return unread[id] }) {
			byPartition[ref] = c
		}
		total += c
	}
	return total, byPartition, len(sizes) > 0
}

// Unread names the receivers of the partitions in progress of which no size was read: what they have copied is not known.
func Unread(moving []store.MoveItem, sizes []source.ReplicaSize) map[int32]bool {
	read := map[int32]bool{}
	for _, s := range sizes {
		read[s.Broker] = true
	}
	out := map[int32]bool{}
	for _, id := range Receivers(moving) {
		if !read[id] {
			out[id] = true
		}
	}
	return out
}

// arriving lists the brokers that a partition gains: those of After that Before has not.
func arriving(it store.MoveItem) []int32 {
	var out []int32
	for _, id := range it.After {
		if !slices.Contains(it.Before, id) {
			out = append(out, id)
		}
	}
	return out
}

// CopiedByReceiver says what each broker that receives has copied. The bytes of a partition are its size times the replicas
// that arrive, so the part of each of them is Bytes over their number: whole for a done partition, and, for one in progress, the
// size the last reading gave to that replica, bounded by the part. Every receiver of a done or running partition is listed.
func CopiedByReceiver(done, moving []store.MoveItem, sizes []source.ReplicaSize) map[int32]int64 {
	type key struct {
		ref    source.PartitionRef
		broker int32
	}
	out := map[int32]int64{}
	for _, it := range done {
		ids := arriving(it)
		for _, id := range ids {
			out[id] += it.Bytes / int64(len(ids))
		}
	}
	part := map[key]int64{} // of the partitions in progress
	for _, it := range moving {
		ids := arriving(it)
		for _, id := range ids {
			part[key{refOf(it), id}] = max(0, it.Bytes/int64(len(ids)))
			out[id] += 0
		}
	}
	for _, s := range sizes {
		k := key{source.PartitionRef{Topic: s.Topic, Partition: s.Partition}, s.Broker}
		if bound, ok := part[k]; ok {
			out[k.broker] += min(max(0, s.Size), bound)
		}
	}
	return out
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
