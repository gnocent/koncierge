package collector

import (
	"context"

	"koncierge/internal/series"
)

// LastValues gives, for each key of a kind that has one, its last value at or
// before t (seconds) in the slices of [from, t] at one step, as the block that
// Series merges over that window would give it: the stored blocks of those
// keys read in a few queries, then the blocks still in memory (the slice that
// has just closed and waits to be stored among them), which win on the same slot
// as they do in Series. A view at a date asks this for every partition of a group
// or a topic at once.
func (c *Cluster) LastValues(ctx context.Context, kind string, keys []string, step int32, from, t int64) (map[string]int64, error) {
	span := spanOf(step)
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
		// The slice that has just closed (the hour before, at the first measure of the next) waits in the
		// buffer until a flush stores it, up to a flush interval: it is behind Pending, not behind Get.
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
	stored, err := c.hist.SeriesSlicesOf(ctx, kind, keys, step, series.SpanStart(from, span), t)
	if err != nil {
		return nil, err
	}
	if c.afterStored != nil {
		c.afterStored()
	}
	type found struct{ ts, v int64 }
	best := make(map[string]found, len(keys))
	take := func(key string, b series.Block) {
		if ts, v, ok := b.LastAtOrBefore(t); ok {
			if f, seen := best[key]; !seen || ts >= f.ts {
				best[key] = found{ts, v}
			}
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
	out := make(map[string]int64, len(best))
	for key, f := range best {
		out[key] = f.v
	}
	return out, nil
}
