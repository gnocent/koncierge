package clusters

import (
	"context"
	"sync"

	"koncierge/internal/source"
)

// The reading of the sample of the keys: each partition from the start of its window, at most the messages that keyBudgets gave it,
// through readPage with a visit: nothing is decoded, filtered or kept, only the raw key goes to the count. One budget of bytes for all
// the partitions, a few partitions at a time. The time budget is the context of the caller.
const keysParallel = 8 // partitions read at the same time

// keysBytes is the bytes read, all partitions together, shared by the offsets each holds in the window (a variable for the tests only).
var keysBytes = 64 << 20

// readKeys reads what ranges holds, counts the keys in kc and says the partitions that failed (also left out of the total, as unread).
// A partition whose reading stopped before the end of what it was given (bytes, time, a full table, a silent leader) is cut.
func (h *handlers) readKeys(ctx context.Context, c *Cluster, topic string, ranges []keyRange, kc *keyCount) map[int32]error {
	return h.readKeysWith(ctx, c, topic, ranges, kc, nil)
}

// readKeysWith is readKeys with the Readers of the source (open, nil when it has none): a few clients for all the partitions, each reading
// up to the end that the one listing gave, as the reading of every partition does.
func (h *handlers) readKeysWith(ctx context.Context, c *Cluster, topic string, ranges []keyRange, kc *keyCount, open func() source.Reader) map[int32]error {
	var pool *readerPool
	if open != nil {
		pool = newReaderPool(open)
		defer pool.close()
	}
	reads, unread := keyBudgets(ranges)
	var mu sync.Mutex // the count and the bytes
	used := map[int32]int{}
	var windows int64
	for _, r := range reads {
		windows += r.Window
	}
	failed := map[int32]error{}
	for _, p := range unread {
		kc.Unread(p)
	}
	for _, r := range reads {
		kc.Window(r.Partition, r.Window)
	}
	end := map[int32]int64{}
	for _, r := range ranges {
		end[r.Partition] = r.End
	}
	sem := make(chan struct{}, keysParallel)
	var wg sync.WaitGroup
	for _, r := range reads {
		sem <- struct{}{}
		wg.Add(1)
		go func(r keyRead) {
			defer func() { <-sem; wg.Done() }()
			budget := max(int(int64(keysBytes)*r.Window/windows), 1)
			visit := func(rec source.Record, size int) bool {
				mu.Lock()
				defer mu.Unlock()
				if used[r.Partition]+size > budget || !kc.Add(r.Partition, rec.Key) {
					return false
				}
				used[r.Partition] += size
				return true
			}
			sp := pageSpec{topic: topic, partition: r.Partition, from: r.From, limit: r.Limit, visit: visit,
				until: &untilBound{byOffset: true, resolved: end[r.Partition], offset: end[r.Partition]}}
			if pool != nil {
				rd := pool.get()
				defer pool.put(rd)
				sp.scan = func(ctx context.Context, topic string, partition int32, from int64, fn func(source.Record) bool) error {
					return rd.ScanTo(ctx, topic, partition, from, end[r.Partition], fn)
				}
			}
			res, err := h.readPage(ctx, c, sp)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err != nil:
				failed[r.Partition] = err
				kc.Unread(r.Partition)
			case res.stopped != "end" && res.stopped != "until" && res.stopped != "limit":
				kc.Cut(r.Partition)
			}
		}(r)
	}
	wg.Wait()
	return failed
}
