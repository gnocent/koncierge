package collector

import (
	"maps"
	"slices"

	"koncierge/internal/source"
)

// keepOfflineSizes completes a reading whose brokers report a log directory failed. A failed directory lists none of
// its replicas, which the metadata says are offline on that broker: the size of each keeps its last value, taken from
// the reading before (itself completed, so that it lasts as long as the failure), instead of vanishing and dragging
// the size of its topic down. A replica whose size is not known, because Koncierge started during the failure, leaves
// its topic without a size (Topology.SizeGaps): a gap in the curve, not a fall.
func (c *Cluster) keepOfflineSizes(t *source.Topology) {
	off := map[int32]bool{}
	for i := range t.LogDirs {
		if d := &t.LogDirs[i]; d.Offline && d.Err == "" {
			off[d.Broker] = true
		}
	}
	t.SizeGaps = nil
	if len(off) == 0 {
		return
	}
	type replica struct {
		topic     string
		partition int32
		broker    int32
	}
	listed := map[replica]bool{}
	for _, r := range t.ReplicaSizes {
		if off[r.Broker] {
			listed[replica{r.Topic, r.Partition, r.Broker}] = true
		}
	}
	last := map[replica]source.ReplicaSize{}
	if prev := c.Latest().Topology; prev != nil {
		for _, r := range prev.ReplicaSizes {
			if off[r.Broker] {
				last[replica{r.Topic, r.Partition, r.Broker}] = r
			}
		}
	}
	var kept []source.ReplicaSize
	gaps := map[string]bool{}
	for i := range t.Topics {
		tp := &t.Topics[i]
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			for _, b := range p.Offline {
				k := replica{tp.Name, p.ID, b}
				if !off[b] || listed[k] {
					continue
				}
				if old, ok := last[k]; ok {
					kept = append(kept, old)
				} else {
					gaps[tp.Name] = true
				}
			}
		}
	}
	if len(kept) > 0 {
		t.ReplicaSizes = slices.Concat(t.ReplicaSizes, kept) // a new slice: the source keeps its own
		t.Sort()
	}
	t.SizeGaps = slices.Sorted(maps.Keys(gaps))
}

// rememberSizes keeps, beside the sizes of the topology just read, those of the reading of the log directories before: the sizes move
// from one reading of the directories to the next, not from one capture to the next (a capture may carry sizes that are older). The
// caller holds c.mu.
func (c *Cluster) rememberSizes(t *source.Topology) {
	if t.LogDirsAt == 0 || t.LogDirsAt == c.sizesAt {
		return
	}
	// The first capture of a reading: a broker taken back later is still listed as kept here.
	var read []int32
	for _, d := range t.LogDirs {
		if d.Err == "" && !d.Offline && !slices.Contains(t.LogDirsKept, d.Broker) && !slices.Contains(read, d.Broker) {
			read = append(read, d.Broker)
		}
	}
	if c.sizesAt != 0 {
		c.latest.SizesBefore, c.latest.SizesBeforeAt = c.sizes, c.sizesAt
		c.latest.SizesSteady = slices.DeleteFunc(slices.Clone(read), func(b int32) bool { return !slices.Contains(c.sizesRead, b) })
	}
	c.sizes, c.sizesAt, c.sizesRead = t.ReplicaSizes, t.LogDirsAt, read
}
