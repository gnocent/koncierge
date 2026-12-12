package collector

import (
	"context"

	"koncierge/internal/series"
)

// SeriesOf is Series for many keys of a kind at once, over the same window and step: what Series gives each of them,
// as a map. A key with no block, stored or in memory, is not in it. The stored blocks of the keys are read together,
// a few queries for the thousand partitions of a topic, not a seek for each slice of each key: the file is classed
// by time, and a series read alone costs a seek per slice.
func (c *Cluster) SeriesOf(ctx context.Context, kind string, keys []string, step int32, from, to int64) (map[string]series.Block, error) {
	span := spanOf(step)
	// The buffer is read before the store, as in Series.
	buffered := map[string][]series.Block{}
	if buf := c.buffer(kind, step); buf != nil {
		c.bufMu.RLock()
		pending := buf.Pending(keys)
		for _, key := range keys {
			buffered[key] = pending[key]
			if b, ok := buf.Get(key); ok {
				buffered[key] = append(buffered[key], b)
			}
		}
		c.bufMu.RUnlock()
	}
	stored, err := c.hist.SeriesSlicesOf(ctx, kind, keys, step, series.SpanStart(from, span), to)
	if err != nil {
		return nil, err
	}
	if c.afterStored != nil {
		c.afterStored()
	}
	out := make(map[string]series.Block, len(keys))
	for _, key := range keys {
		var decoded []series.Block
		for _, sb := range stored[key] {
			d, err := series.Decode(sb.Data)
			if err != nil {
				c.log.Warn("corrupt series block", "kind", kind, "key", key, "start", sb.Start, "err", err)
				continue
			}
			decoded = append(decoded, d)
		}
		decoded = append(decoded, buffered[key]...)
		if len(decoded) > 0 {
			out[key] = series.Merge(decoded...)
		}
	}
	return out, nil
}

// foldBatch is how many keys FoldSeries reads at a time: the encoded slices of a batch are all it holds.
const foldBatch = 100

// FoldSeries is SeriesOf for a reader that sums what it reads into something smaller than the series: it hands each block of each key
// to emit, key after key and in time order, and keeps none. The slots of the block are reused for the next one, so emit copies what
// it keeps. The blocks are the stored ones and those still in memory; for a slot that both hold, the one in memory wins, as in SeriesOf.
func (c *Cluster) FoldSeries(ctx context.Context, kind string, keys []string, step int32, from, to int64, emit func(key string, b series.Block)) error {
	span := spanHour
	if step == StepAgg {
		span = spanDay
	}
	var vals []int64
	for lo := 0; lo < len(keys); lo += foldBatch {
		batch := keys[lo:min(lo+foldBatch, len(keys))]
		buffered := map[string][]series.Block{}
		if buf := c.buffer(kind, step); buf != nil {
			c.bufMu.RLock()
			pending := buf.Pending(batch)
			for _, key := range batch {
				buffered[key] = pending[key]
				if b, ok := buf.Get(key); ok {
					buffered[key] = append(buffered[key], b)
				}
			}
			c.bufMu.RUnlock()
		}
		stored, err := c.hist.SeriesSlicesOf(ctx, kind, batch, step, series.SpanStart(from, span), to)
		if err != nil {
			return err
		}
		if c.afterStored != nil {
			c.afterStored()
		}
		for _, key := range batch {
			// A slice in memory is laid over the stored one that starts where it does, as Merge does: the measures that it holds win.
			mem := buffered[key]
			used := make([]bool, len(mem))
			for _, sb := range stored[key] {
				d, err := series.DecodeInto(sb.Data, vals)
				if err != nil {
					c.log.Warn("corrupt series block", "kind", kind, "key", key, "start", sb.Start, "err", err)
					continue
				}
				vals = d.Vals[:cap(d.Vals)]
				for i, m := range mem {
					if m.Start == d.Start && m.Step == d.Step {
						used[i] = true
						// The block in memory may run past the stored one: its tail is kept, as Merge does.
						for len(d.Vals) < len(m.Vals) {
							d.Vals = append(d.Vals, series.Missing)
						}
						for j, v := range m.Vals {
							if v != series.Missing {
								d.Vals[j] = v
							}
						}
						vals = d.Vals[:cap(d.Vals)]
					}
				}
				emit(key, d)
			}
			for i, m := range mem {
				if !used[i] {
					emit(key, m)
				}
			}
		}
	}
	return nil
}
