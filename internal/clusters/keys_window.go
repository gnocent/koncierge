package clusters

import "slices"

// The budgets of the sample of the keys: the same window of time for every partition (its offsets are given by the caller, one listing by
// date), and a budget of messages shared in proportion to the offsets each partition holds in it. Pure: it reads nothing.
const (
	keysMessages   = 50_000 // messages read, all partitions together
	keysPartitions = 1_000  // partitions read; the others are said unread
)

// keyRange is what a partition holds in the window: the offsets from Start to End (excluded).
type keyRange struct {
	Partition  int32
	Start, End int64
}

func (r keyRange) offsets() int64 { return max(r.End-r.Start, 0) }

// keyRead is what to read of a partition: from its start, at most Limit messages. Window is what it holds in the window.
type keyRead struct {
	Partition int32
	From      int64
	Limit     int
	Window    int64
}

// keyBudgets shares the budget. Within the budget each partition is read whole. Past it each gets the part of the budget that its
// offsets are of the offsets of all, from the start of the window: the same proportion read everywhere, so the same hours. A partition
// with nothing in the window is not read and weighs nothing. Past keysPartitions the first (by number) are read and the others are said
// unread, never read in part.
func keyBudgets(ranges []keyRange) (reads []keyRead, unread []int32) {
	ranges = slices.Clone(ranges)
	slices.SortFunc(ranges, func(a, b keyRange) int { return int(a.Partition) - int(b.Partition) })
	var full []keyRange
	for _, r := range ranges {
		if r.offsets() == 0 {
			continue
		}
		if len(full) == keysPartitions {
			unread = append(unread, r.Partition)
			continue
		}
		full = append(full, r)
	}
	var total int64
	for _, r := range full {
		total += r.offsets()
	}
	for _, r := range full {
		limit := r.offsets()
		if total > keysMessages {
			limit = max(limit*keysMessages/total, 1)
		}
		reads = append(reads, keyRead{Partition: r.Partition, From: r.Start, Limit: int(limit), Window: r.offsets()})
	}
	return reads, unread
}
