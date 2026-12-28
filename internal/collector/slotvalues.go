package collector

import (
	"context"

	"koncierge/internal/series"
)

// SlotValues gives, for each key of a kind of the series of 5 minutes, the measure of each of
// the slots asked (Unix seconds, any second of the slot), in the order of the slots, series.Missing
// where a slot has none. A key that has none of them is left out. Unlike LastValues it never
// falls back on an earlier slot: a gap in the collection is a gap in the answer. It reads the
// stored blocks of the keys in a few queries, then the blocks still in memory (those of the slices that have
// just closed and are not stored yet, then those in progress), which win on the same slot as they do in Series.
func (c *Cluster) SlotValues(ctx context.Context, kind string, keys []string, slots []int64) (map[string][]int64, error) {
	return c.SlotValuesAt(ctx, kind, keys, StepAgg, slots)
}

// SlotValuesAt is SlotValues for the series kept at another step, the slots being those of that step: StepCoarse for the
// measures of the agents, which are a minute apart within retention.coarse.
func (c *Cluster) SlotValuesAt(ctx context.Context, kind string, keys []string, step int32, slots []int64) (map[string][]int64, error) {
	out := make(map[string][]int64, len(keys))
	if len(keys) == 0 || len(slots) == 0 {
		return out, nil
	}
	lo, hi := slots[0], slots[0]
	for _, t := range slots {
		lo, hi = min(lo, t), max(hi, t)
	}
	// The buffer is read before the store: a flush that commits in between leaves the closed slice in the
	// store, read after, and a block read on both sides is a repeat that the slot settles. The other way round,
	// the slice is in neither.
	type buffered struct {
		key   string
		block series.Block
	}
	var inMemory []buffered
	if buf := c.buffer(kind, step); buf != nil {
		c.bufMu.RLock()
		// The slices that have just closed (the day before at midnight) wait in the buffer until they are
		// stored, which takes up to a flush interval: they are older than the block in progress.
		pending := buf.Pending(keys)
		for _, key := range keys {
			for _, b := range pending[key] {
				inMemory = append(inMemory, buffered{key, b})
			}
			if b, ok := buf.Get(key); ok {
				inMemory = append(inMemory, buffered{key, b})
			}
		}
		c.bufMu.RUnlock()
	}
	span := spanDay
	if step < StepAgg {
		span = spanHour
	}
	stored, err := c.hist.SeriesSlicesOf(ctx, kind, keys, step, series.SpanStart(lo, span), hi)
	if err != nil {
		return nil, err
	}
	if c.afterStored != nil {
		c.afterStored()
	}
	take := func(key string, b series.Block) {
		for i, t := range slots {
			v, ok := b.At(t)
			if !ok {
				continue
			}
			row := out[key]
			if row == nil {
				row = make([]int64, len(slots))
				for j := range row {
					row[j] = series.Missing
				}
				out[key] = row
			}
			row[i] = v
		}
	}
	var vals []int64
	for key, blocks := range stored {
		for _, sb := range blocks {
			b, err := series.DecodeInto(sb.Data, vals)
			vals = b.Vals
			if err != nil {
				c.log.Warn("corrupt series block", "kind", kind, "key", key, "start", sb.Start, "err", err)
				continue
			}
			take(key, b)
		}
	}
	for _, k := range inMemory { // after the store: they win on the same slot, as in Series
		take(k.key, k.block)
	}
	return out, nil
}

// Flush stores the series that are kept in memory, which the collection does by itself every few
// seconds; the relative rules read the stored ones, so a test that drives the cycles by hand and a
// clock that goes by days asks for it.
func (c *Cluster) Flush(ctx context.Context) { c.flush(ctx) }
