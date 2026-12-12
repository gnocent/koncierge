package store

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"slices"
)

// Series times are in seconds.
const (
	// seriesLookback is how far before a window a block may start and still
	// overlap it. The store does not read the blocks, so it does not know
	// their length: a slice lasts a day at most, the reader filters values.
	seriesLookback = 24 * 3600
	maxSeriesTime  = int64(1) << 42 // a date in seconds that converts to ms without overflow
	// seriesBatch bounds a transaction of PutSeries: the WAL grows with the
	// pages of its largest transaction, and is checkpointed between two.
	seriesBatch = 20000
)

// SeriesBlock is one slice of an encoded series (internal/series); the
// store does not read Data.
type SeriesBlock struct {
	Key   string
	Start int64 // seconds
	Step  int32 // seconds
	Data  []byte
}

// PutSeries writes blocks in the files of the weeks of their Start, replacing
// the block of this run with the same key, step and start. Each run has its
// own segment: at a restart the buffers start over on the current hour, and
// must not overwrite the slice already stored.
func (h *History) PutSeries(ctx context.Context, kind string, blocks []SeriesBlock) error {
	done, err := h.writing()
	if err != nil {
		return err
	}
	defer done()
	for len(blocks) > 0 {
		wk := WeekOf(blocks[0].Start * 1000)
		same := make([]SeriesBlock, 0, len(blocks))
		var rest []SeriesBlock // blocks of another week: a flush spans at most a Monday
		for _, b := range blocks {
			if ms := b.Start * 1000; ms >= wk.FromMs && ms < wk.ToMs {
				same = append(same, b)
			} else {
				rest = append(rest, b)
			}
		}
		if err := h.putWeek(ctx, wk, kind, same); err != nil {
			return err
		}
		blocks = rest
	}
	return nil
}

func (h *History) putWeek(ctx context.Context, wk Week, kind string, blocks []SeriesBlock) error {
	d, err := h.week(ctx, wk, true)
	if err != nil {
		return err
	}
	h.idMu.Lock()
	defer h.idMu.Unlock()
	ids, err := h.seriesIDs(ctx, d, kind, blocks)
	if err != nil {
		return err
	}
	rows := make([]seriesRow, len(blocks))
	for i := range blocks {
		rows[i] = seriesRow{kid: ids[blocks[i].Key], block: &blocks[i]}
	}
	// In the order of the primary key (step, start, kid): the pages of the tree are written
	// once each, not once per block, and the blocks in progress of a slice share pages.
	slices.SortFunc(rows, func(a, b seriesRow) int {
		return cmp.Or(cmp.Compare(a.block.Step, b.block.Step), cmp.Compare(a.block.Start, b.block.Start), cmp.Compare(a.kid, b.kid))
	})
	for len(rows) > 0 {
		n := min(len(rows), seriesBatch)
		if err := h.putRows(ctx, d, rows[:n]); err != nil {
			return err
		}
		rows = rows[n:]
	}
	return nil
}

// seriesRow is a block with the id of its key in the file written.
type seriesRow struct {
	kid   int64
	block *SeriesBlock
}

func (h *History) putRows(ctx context.Context, d *weekDB, rows []seriesRow) error {
	tx, err := d.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // no effect after the commit
	st, err := tx.PrepareContext(ctx, `INSERT INTO series_block(kid, step, start, seg, data) VALUES (?,?,?,?,?)
		ON CONFLICT (step, start, kid, seg) DO UPDATE SET data = excluded.data`)
	if err != nil {
		return err
	}
	defer st.Close()
	for _, r := range rows {
		if _, err := st.ExecContext(ctx, r.kid, int64(r.block.Step), r.block.Start, h.seg, r.block.Data); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	d.startsChanged()
	return nil
}

// seriesIDs gives the id of every key of the blocks in the file of d, adding
// the new ones. A file keeps each key once, its blocks hold a small integer.
// Only the week being written is held in memory: a flush spans at most a
// Monday, and a key is read back from the file at the change of week.
func (h *History) seriesIDs(ctx context.Context, d *weekDB, kind string, blocks []SeriesBlock) (map[string]int64, error) {
	if h.idWeek != d.Key {
		h.ids, h.idWeek = map[string]map[string]int64{}, d.Key
		err := queryRows(ctx, d.r, `SELECT id, kind, key FROM series_key`, nil, func(r *sql.Rows) error {
			var id int64
			var kind, key string
			if err := r.Scan(&id, &kind, &key); err != nil {
				return err
			}
			if h.ids[kind] == nil {
				h.ids[kind] = map[string]int64{}
			}
			h.ids[kind][key] = id
			return nil
		})
		if err != nil {
			h.idWeek = ""
			return nil, err
		}
	}
	ids := h.ids[kind]
	if ids == nil {
		ids = map[string]int64{}
		h.ids[kind] = ids
	}
	var fresh []string
	for i := range blocks {
		if _, ok := ids[blocks[i].Key]; !ok {
			fresh = append(fresh, blocks[i].Key)
		}
	}
	if len(fresh) == 0 {
		return ids, nil
	}
	slices.Sort(fresh)
	fresh = slices.Compact(fresh)
	tx, err := d.w.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() // no effect after the commit
	st, err := tx.PrepareContext(ctx, `INSERT INTO series_key(kind, key) VALUES (?,?)
		ON CONFLICT (kind, key) DO UPDATE SET kind = excluded.kind RETURNING id`)
	if err != nil {
		return nil, err
	}
	defer st.Close()
	added := make([]int64, len(fresh))
	for i, key := range fresh {
		if err := st.QueryRowContext(ctx, kind, key).Scan(&added[i]); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	for i, key := range fresh {
		ids[key] = added[i]
	}
	return ids, nil
}

// seriesWeeks returns the weeks that may hold a block overlapping [from, to].
func (h *History) seriesWeeks(ctx context.Context, from, to int64) ([]*weekDB, error) {
	return h.blockWeeks(ctx, from-seriesLookback, to)
}

// blockWeeks returns the weeks that may hold a block starting in [since, to].
func (h *History) blockWeeks(ctx context.Context, since, to int64) ([]*weekDB, error) {
	since = min(max(since, 0), maxSeriesTime)
	to = min(max(to, 0), maxSeriesTime)
	return h.weeksBetween(ctx, since*1000, to*1000)
}

// GetSeries returns the blocks of a series that may overlap [from, to], every
// step and run together, ordered by start, segment and step. A block found
// starts at most a day before from: the fine filter is done on the values.
func (h *History) GetSeries(ctx context.Context, kind, key string, from, to int64) ([]SeriesBlock, error) {
	weeks, err := h.seriesWeeks(ctx, from, to)
	if err != nil {
		return nil, err
	}
	type found struct {
		SeriesBlock
		seg int64
	}
	var out []SeriesBlock
	for _, d := range weeks {
		names, err := seriesNamed(ctx, d.r, kind, key, key+"\x00")
		if err != nil || len(names) == 0 {
			if err != nil {
				return nil, err
			}
			continue
		}
		steps, err := blockSteps(ctx, d.r)
		if err != nil {
			return nil, err
		}
		var week []found
		for _, step := range steps {
			starts, err := d.startsOf(ctx, step, from-seriesLookback, to)
			if err != nil {
				return nil, err
			}
			err = eachBlockOf(ctx, d.r, step, starts, names, func(_ seriesName, start, seg int64, data []byte) error {
				week = append(week, found{SeriesBlock{Key: key, Start: start, Step: int32(step), Data: bytes.Clone(data)}, seg})
				return nil
			})
			if err != nil {
				return nil, err
			}
		}
		slices.SortFunc(week, func(a, b found) int {
			return cmp.Or(cmp.Compare(a.Start, b.Start), cmp.Compare(a.seg, b.seg), cmp.Compare(a.Step, b.Step))
		})
		for _, f := range week {
			out = append(out, f.SeriesBlock)
		}
	}
	return out, nil
}

// SeriesKeys lists, sorted, the keys of a kind with a block that may overlap
// [from, to]. The steps given are the only ones read, the blocks of every
// step otherwise: a kind that is held at one step (the aggregates of a day)
// does not make the store read the fine blocks of the others.
func (h *History) SeriesKeys(ctx context.Context, kind string, from, to int64, steps ...int32) ([]string, error) {
	weeks, err := h.seriesWeeks(ctx, from, to)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, d := range weeks {
		var list []int64
		for _, s := range steps {
			list = append(list, int64(s))
		}
		if len(list) == 0 {
			if list, err = blockSteps(ctx, d.r); err != nil {
				return nil, err
			}
		}
		for _, step := range list {
			err := queryRows(ctx, d.r, seriesKeysSQL, []any{kind, step, from - seriesLookback, to}, func(r *sql.Rows) error {
				var key string
				if err := r.Scan(&key); err != nil {
					return err
				}
				out = append(out, key)
				return nil
			})
			if err != nil {
				return nil, err
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// PruneSeries deletes the blocks of a kind and a step that start before
// before, in every week. The caller keeps the length of a slice in hand, so
// as not to cut a measure still retained. It returns how many were deleted.
func (h *History) PruneSeries(ctx context.Context, kind string, step int32, before int64) (int64, error) {
	done, err := h.writing()
	if err != nil {
		return 0, err
	}
	defer done()
	var total int64
	for _, wk := range h.weekList() {
		if wk.FromMs/1000 >= before {
			continue
		}
		d, err := h.week(ctx, wk, false)
		if err != nil {
			return total, err
		}
		if d == nil {
			continue
		}
		res, err := d.w.ExecContext(ctx, `DELETE FROM series_block WHERE kid IN (SELECT id FROM series_key WHERE kind = ?)
			AND step = ? AND start < ?`, kind, int64(step), before)
		if err != nil {
			return total, err
		}
		d.startsChanged()
		n, err := res.RowsAffected()
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}
