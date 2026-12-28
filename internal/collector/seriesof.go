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
	span := spanOf(step)
	var vals, over []int64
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
			// What is laid over a slice, as Merge does: the measures that it holds win. The blocks of one slice are one per run of the
			// server (a restart opens a segment), and the slice in memory comes last. All of them are laid over the first and the slice is
			// emitted once: a reader that sums would count twice what two of them hold.
			mem := buffered[key]
			used := make([]bool, len(mem))
			blocks := stored[key]
			for i := 0; i < len(blocks); {
				var d series.Block
				j := i
				for ; j < len(blocks) && blocks[j].Start == blocks[i].Start; j++ {
					into := vals
					if d.Step != 0 {
						into = over
					}
					s, err := series.DecodeInto(blocks[j].Data, into)
					if err != nil {
						c.log.Warn("corrupt series block", "kind", kind, "key", key, "start", blocks[j].Start, "err", err)
						continue
					}
					if d.Step == 0 {
						d = s
					} else {
						over = s.Vals[:cap(s.Vals)]
						d.Vals = layOver(d.Vals, s.Vals)
					}
					vals = d.Vals[:cap(d.Vals)]
				}
				i = j
				if d.Step == 0 {
					continue
				}
				for k, m := range mem {
					if m.Start == d.Start && m.Step == d.Step {
						used[k] = true
						d.Vals = layOver(d.Vals, m.Vals)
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

// layOver writes the measures of vals over those of base, which start at the same date: base grows when vals run past it.
func layOver(base, vals []int64) []int64 {
	for len(base) < len(vals) {
		base = append(base, series.Missing)
	}
	for i, v := range vals {
		if v != series.Missing {
			base[i] = v
		}
	}
	return base
}
