package store

import (
	"bytes"
	"context"
	"database/sql"
	"strings"
)

// keysPerQuery bounds the keys named in one query, well under the variables
// SQLite takes.
const keysPerQuery = 500

// SeriesSlicesOf is SeriesSlices for many keys of one kind at once: the
// blocks of one step that start in [since, to] (seconds), by key, each in
// start and segment order. A view at a date reads the positions of a group on
// thousands of partitions: one query per few hundred keys, not two per key.
func (h *History) SeriesSlicesOf(ctx context.Context, kind string, keys []string, step int32, since, to int64) (map[string][]SeriesBlock, error) {
	out := map[string][]SeriesBlock{}
	if len(keys) == 0 {
		return out, nil
	}
	weeks, err := h.blockWeeks(ctx, since, to)
	if err != nil {
		return nil, err
	}
	for _, d := range weeks {
		starts, err := d.startsOf(ctx, int64(step), since, to)
		if err != nil {
			return nil, err
		}
		if len(starts) == 0 {
			continue
		}
		for lo := 0; lo < len(keys); lo += keysPerQuery {
			chunk := keys[lo:min(lo+keysPerQuery, len(keys))]
			args := make([]any, 0, len(chunk)+1)
			args = append(args, kind)
			for _, k := range chunk {
				args = append(args, k)
			}
			var names []seriesName
			err := queryRows(ctx, d.r, `SELECT id, key FROM series_key WHERE kind = ? AND key IN (?`+strings.Repeat(",?", len(chunk)-1)+`)`, args, func(r *sql.Rows) error {
				var n seriesName
				if err := r.Scan(&n.id, &n.key); err != nil {
					return err
				}
				names = append(names, n)
				return nil
			})
			if err != nil {
				return nil, err
			}
			err = eachBlockOf(ctx, d.r, int64(step), starts, names, func(n seriesName, start, _ int64, data []byte) error {
				out[n.key] = append(out[n.key], SeriesBlock{Key: n.key, Step: step, Start: start, Data: bytes.Clone(data)})
				return nil
			})
			if err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}
