package diag

import (
	"slices"

	"koncierge/internal/source"
)

// PartitionNow is the state of one partition in a capture.
type PartitionNow struct {
	Ref      source.PartitionRef
	Known    bool // false: not in the capture (its topic is gone)
	Replicas []int32
	ISR      []int32
	Min      int32 // min.insync.replicas, or the usual 2 when not read (as moves.Health)
	Under    bool  // fewer in-sync replicas than Min
}

// PartitionsNow reads some partitions in a capture, in the order given, and the brokers that are out of the ISR of every one of
// them still under its minimum: their common point, said without a cause. With none under its minimum there is no common point.
func PartitionsNow(t *source.Topology, refs []source.PartitionRef) (out []PartitionNow, common []int32) {
	out = make([]PartitionNow, 0, len(refs))
	first := true
	for _, ref := range refs {
		now := PartitionNow{Ref: ref}
		var adding []int32
		var tp *source.Topic
		if t != nil {
			tp = t.Topic(ref.Topic)
		}
		if tp != nil {
			for i := range tp.Partitions {
				p := &tp.Partitions[i]
				if p.ID != ref.Partition {
					continue
				}
				now.Known, now.Replicas, now.ISR = true, p.Replicas, p.ISR
				adding = p.Adding
				now.Min = tp.MinISR
				if now.Min == 0 {
					now.Min = min(2, int32(len(p.Replicas)))
				}
				now.Min = p.Need(now.Min, t.MinBounded())
				now.Under = int32(len(p.ISR)) < now.Min
				break
			}
		}
		out = append(out, now)
		if !now.Under {
			continue
		}
		var outside []int32
		for _, id := range now.Replicas {
			if !slices.Contains(now.ISR, id) && !slices.Contains(adding, id) {
				outside = append(outside, id)
			}
		}
		if first {
			common, first = outside, false
			continue
		}
		common = slices.DeleteFunc(common, func(id int32) bool { return !slices.Contains(outside, id) })
	}
	slices.Sort(common)
	if len(common) == 0 {
		common = nil
	}
	return out, common
}
