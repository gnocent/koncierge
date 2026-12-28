package store

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"math"
	"slices"
	"strings"

	"koncierge/internal/source"
)

// KnownBrokers returns the last description of every broker seen at or
// before t (ms), the ones gone included: Kafka stops listing a lost broker,
// and only this memory says on which machine and in which rack it ran.
func (h *History) KnownBrokers(ctx context.Context, t int64) (map[int32]source.Broker, error) {
	out := map[int32]source.Broker{}
	weeks := h.weekList()
	for i := len(weeks) - 1; i >= 0; i-- {
		if weeks[i].FromMs > t {
			continue
		}
		d, err := h.week(ctx, weeks[i], false)
		if err != nil {
			return nil, err
		}
		if d == nil {
			continue
		}
		err = queryRows(ctx, d.r, `SELECT id, host, port, rack, MAX(valid_from) FROM broker_iv WHERE valid_from <= ? GROUP BY id`, []any{t}, func(r *sql.Rows) error {
			var b source.Broker
			var rack sql.NullString
			var from int64
			if err := r.Scan(&b.ID, &b.Host, &b.Port, &rack, &from); err != nil {
				return err
			}
			if _, ok := out[b.ID]; !ok {
				b.Rack = rack.String
				out[b.ID] = b
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// SeriesBlocks returns the blocks of every key of a kind and step that start
// in [since, to] (seconds), ordered by key, start and segment. It reads a
// whole kind at once: the aggregates of a date, not the detail.
func (h *History) SeriesBlocks(ctx context.Context, kind string, step int32, since, to int64) ([]SeriesBlock, error) {
	var out []SeriesBlock
	err := h.EachSeriesBlock(ctx, kind, step, since, to, func(b SeriesBlock) error {
		b.Data = bytes.Clone(b.Data)
		out = append(out, b)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// The blocks of a key are in start and segment order already, and stay so.
	slices.SortStableFunc(out, func(a, b SeriesBlock) int { return strings.Compare(a.Key, b.Key) })
	return out, nil
}

// EachSeriesBlock calls fn with the blocks that SeriesBlocks returns, week by
// week in time order, one at a time: a day of the detail of 100,000 partitions
// is millions of blocks. The blocks of a key come in start and segment order;
// the keys come in no order of their own (the file is classed by time). Data
// is the store's own until fn returns: fn copies what it keeps.
func (h *History) EachSeriesBlock(ctx context.Context, kind string, step int32, since, to int64, fn func(SeriesBlock) error) error {
	return h.EachSeriesBlockUnder(ctx, kind, "", step, since, to, fn)
}

// EachSeriesBlockUnder is EachSeriesBlock for the keys that start with prefix,
// found by a range of the index of the keys: the partitions of one topic
// ("topic/") in a cluster of 100,000 cost their own blocks only (a seek for each
// of them, key by key). An empty prefix is every key: the file is read in the
// order of its key, the slices one after the other, the keys of each in the
// order of their ids; the blocks of the other kinds of the step are skipped.
func (h *History) EachSeriesBlockUnder(ctx context.Context, kind, prefix string, step int32, since, to int64, fn func(SeriesBlock) error) error {
	weeks, err := h.blockWeeks(ctx, since, to)
	if err != nil {
		return err
	}
	var hi string
	if prefix != "" {
		// From the prefix up to the same text with its last byte raised.
		last := len(prefix) - 1
		hi = prefix[:last] + string(prefix[last]+1)
	}
	for _, d := range weeks {
		if prefix == "" {
			if err := eachBlockOfKind(ctx, d.r, kind, int64(step), since, to, fn); err != nil {
				return err
			}
			continue
		}
		// The series of the kind that the prefix names, by key, then the slices of the window: the blocks of a
		// series come one after the other whatever the order of the file.
		names, err := seriesNamed(ctx, d.r, kind, prefix, hi)
		if err != nil {
			return err
		}
		starts, err := d.startsOf(ctx, int64(step), since, to)
		if err != nil {
			return err
		}
		b := SeriesBlock{Step: step}
		err = eachBlockOf(ctx, d.r, int64(step), starts, names, func(n seriesName, start, _ int64, data []byte) error {
			b.Key, b.Start, b.Data = n.key, start, data
			return fn(b)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// SeriesSlices returns the blocks of one step of a series that start in
// [since, to] (seconds), ordered by start and segment. The caller knows the
// length of its slices and names only those of its window: the page of a topic
// of 1,200 partitions reads thousands of series.
func (h *History) SeriesSlices(ctx context.Context, kind, key string, step int32, since, to int64) ([]SeriesBlock, error) {
	weeks, err := h.blockWeeks(ctx, since, to)
	if err != nil {
		return nil, err
	}
	var out []SeriesBlock
	for _, d := range weeks {
		names, err := seriesNamed(ctx, d.r, kind, key, key+"\x00")
		if err != nil {
			return nil, err
		}
		starts, err := d.startsOf(ctx, int64(step), since, to)
		if err != nil {
			return nil, err
		}
		err = eachBlockOf(ctx, d.r, int64(step), starts, names, func(_ seriesName, start, _ int64, data []byte) error {
			out = append(out, SeriesBlock{Key: key, Step: step, Start: start, Data: bytes.Clone(data)})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// StaleSpans are the silences of the brokers that the collection heard between from and to (ms), by broker, oldest
// first: from the cycle that began one to the capture that heard the broker again, math.MaxInt64 while it lasts.
func (h *History) StaleSpans(ctx context.Context, from, to int64) (map[int32][][2]int64, error) {
	out := map[int32][][2]int64{}
	type silence struct {
		broker int32
		since  int64
	}
	seen := map[silence]bool{}
	weeks := h.weekList()
	next := int64(math.MaxInt64) // the start of the week that follows the one read
	for i := len(weeks) - 1; i >= 0; i-- {
		if weeks[i].FromMs > to {
			continue
		}
		d, err := h.week(ctx, weeks[i], false)
		if err != nil {
			return nil, err
		}
		if d == nil {
			continue
		}
		// A silence that goes on into a week is written again there: the newest row says how it ended. One that a week
		// leaves open and the next does not take up ended with the week.
		err = queryRows(ctx, d.r, `SELECT broker, since, valid_to FROM broker_stale_iv WHERE (valid_to IS NULL OR valid_to > ?) AND since <= ? ORDER BY since DESC`,
			[]any{from, to}, func(r *sql.Rows) error {
				var k silence
				var end sql.NullInt64
				if err := r.Scan(&k.broker, &k.since, &end); err != nil {
					return err
				}
				if !seen[k] {
					seen[k] = true
					until := next
					if end.Valid {
						until = end.Int64
					}
					out[k.broker] = append(out[k.broker], [2]int64{k.since, until})
				}
				return nil
			})
		if err != nil {
			return nil, err
		}
		if weeks[i].FromMs <= from {
			break
		}
		next = weeks[i].FromMs
	}
	for _, spans := range out {
		slices.SortFunc(spans, func(a, b [2]int64) int { return cmp.Compare(a[0], b[0]) })
	}
	return out, nil
}
