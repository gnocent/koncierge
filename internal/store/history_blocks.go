package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"slices"
	"sort"
)

// The blocks of a file are classed by time: the key of series_block is
// (step, start, kid, seg), so that the blocks in progress of one slice are
// neighbours and a flush writes a few pages, not one per series. The price is
// on the reads of one series: its blocks are no longer side by side, one is
// found per slice, by a seek. The slices that a file holds are listed first
// (blockStarts, a seek each: the store does not know how long a slice is), then
// each series is looked up in them (blocksOfSQL).
const (
	// blockStartsSQL lists the distinct starts of a step in [?2, ?3], in order, one seek per start.
	blockStartsSQL = `WITH RECURSIVE s(start) AS (
			SELECT MIN(start) FROM series_block WHERE step = ?1 AND start >= ?2 AND start <= ?3
			UNION ALL
			SELECT (SELECT MIN(start) FROM series_block WHERE step = ?1 AND start > s.start AND start <= ?3) FROM s WHERE s.start IS NOT NULL
		) SELECT start FROM s WHERE start IS NOT NULL`
	// blockStepsSQL lists the distinct steps, in order.
	blockStepsSQL = `WITH RECURSIVE s(step) AS (
			SELECT MIN(step) FROM series_block
			UNION ALL
			SELECT (SELECT MIN(step) FROM series_block WHERE step > s.step) FROM s WHERE s.step IS NOT NULL
		) SELECT step FROM s WHERE step IS NOT NULL`
	// seriesKeysSQL names the series of a kind with a block of a step in a window of starts.
	seriesKeysSQL = `SELECT DISTINCT k.key FROM series_block b JOIN series_key k ON k.id = b.kid
		WHERE k.kind = ? AND b.step = ? AND b.start >= ? AND b.start <= ?`
	// kindBlocksSQL reads the blocks of a step in a window of starts, in the order of the file, those of the series
	// with an id in a range (the ids of a kind lie together, the rows of the other kinds are mostly passed by the
	// range, before their data is read; the exact test is the caller's).
	kindBlocksSQL = `SELECT kid, start, data FROM series_block
		WHERE step = ? AND start >= ? AND start <= ? AND kid >= ? AND kid <= ?
		ORDER BY start, kid, seg`
	// blocksOfSQL reads the blocks of the series with an id in a range, in the slices of a JSON list of starts: one
	// seek per slice, then the rows of the range.
	blocksOfSQL = `SELECT kid, start, seg, data FROM series_block
		WHERE step = ? AND start IN (SELECT value FROM json_each(?)) AND kid >= ? AND kid <= ?`
)

// seriesName is a series of a file: its id and its key.
type seriesName struct {
	id  int64
	key string
}

// blockStarts lists, in order, the starts of the slices of a step that a file
// holds in [since, to].
func blockStarts(ctx context.Context, db *sql.DB, step, since, to int64) ([]int64, error) {
	var out []int64
	err := queryRows(ctx, db, blockStartsSQL, []any{step, since, to}, func(r *sql.Rows) error {
		var s int64
		if err := r.Scan(&s); err != nil {
			return err
		}
		out = append(out, s)
		return nil
	})
	return out, err
}

// startsOf gives the starts of the slices of a step in [since, to] that the
// file holds: the whole list of the step is read once and kept until the
// blocks of the file change. The list is shared, the caller does not edit it.
func (d *weekDB) startsOf(ctx context.Context, step, since, to int64) ([]int64, error) {
	d.startsMu.Lock()
	list, ok := d.starts[step]
	gen := d.startsGen
	d.startsMu.Unlock()
	if !ok {
		var err error
		if list, err = blockStarts(ctx, d.r, step, 0, math.MaxInt64); err != nil {
			return nil, err
		}
		d.startsMu.Lock()
		if d.startsGen == gen { // no write came in between, or the list would be the one before it
			if d.starts == nil {
				d.starts = map[int64][]int64{}
			}
			d.starts[step] = list
		}
		d.startsMu.Unlock()
	}
	lo := sort.Search(len(list), func(i int) bool { return list[i] >= since })
	hi := sort.Search(len(list), func(i int) bool { return list[i] > to })
	return list[lo:max(lo, hi)], nil
}

// startsChanged drops the lists of starts: blocks were written or deleted.
func (d *weekDB) startsChanged() {
	d.startsMu.Lock()
	d.startsGen++
	d.starts = nil
	d.startsMu.Unlock()
}

// blockSteps lists the steps that a file holds blocks of.
func blockSteps(ctx context.Context, db *sql.DB) ([]int64, error) {
	var out []int64
	err := queryRows(ctx, db, blockStepsSQL, nil, func(r *sql.Rows) error {
		var s int64
		if err := r.Scan(&s); err != nil {
			return err
		}
		out = append(out, s)
		return nil
	})
	return out, err
}

// seriesNamed lists the series of a kind whose key is in [lo, hi) (hi empty:
// without upper bound), by key.
func seriesNamed(ctx context.Context, db *sql.DB, kind, lo, hi string) ([]seriesName, error) {
	q, args := `SELECT id, key FROM series_key WHERE kind = ? AND key >= ?`, []any{kind, lo}
	if hi != "" {
		q, args = q+` AND key < ?`, append(args, hi)
	}
	var out []seriesName
	err := queryRows(ctx, db, q+` ORDER BY key`, args, func(r *sql.Rows) error {
		var n seriesName
		if err := r.Scan(&n.id, &n.key); err != nil {
			return err
		}
		out = append(out, n)
		return nil
	})
	return out, err
}

// blocksPerRead bounds the series that one read of eachBlockOf takes: the
// blocks of that many series are in memory at once. Their ids are mostly
// consecutive (a kind is made in the order of its keys), so their blocks lie
// together in a slice: a run of ids is read by one seek per slice and the rows
// that follow, not one seek per series and slice.
const (
	blocksPerRead = 256
	// idGap is the largest hole between two ids that a run reads through (the rows of other
	// series in it are passed): a wider one starts a run of its own.
	idGap = 8
)

// eachBlockOf calls fn with the blocks of a step that the series hold in the
// slices that start at starts, series by series (in the order given), each in
// start and segment order. The blocks of a few hundred series are in memory at
// a time, not those of the whole kind; data is valid until fn returns.
func eachBlockOf(ctx context.Context, db *sql.DB, step int64, starts []int64, names []seriesName, fn func(n seriesName, start, seg int64, data []byte) error) error {
	if len(starts) == 0 || len(names) == 0 {
		return nil
	}
	list, err := json.Marshal(starts)
	if err != nil {
		return err
	}
	st, err := db.PrepareContext(ctx, blocksOfSQL)
	if err != nil {
		return err
	}
	defer st.Close()
	type found struct {
		n          int // index in the group
		start, seg int64
		data       []byte
	}
	var rows []found
	for lo := 0; lo < len(names); lo += blocksPerRead {
		group := names[lo:min(lo+blocksPerRead, len(names))]
		index := make(map[int64]int, len(group))
		ids := make([]int64, len(group))
		for i, n := range group {
			ids[i], index[n.id] = n.id, i
		}
		slices.Sort(ids)
		rows = rows[:0]
		for from := 0; from < len(ids); {
			to := from + 1
			for to < len(ids) && ids[to]-ids[to-1] <= idGap {
				to++
			}
			err := func() error {
				rs, err := st.QueryContext(ctx, step, string(list), ids[from], ids[to-1])
				if err != nil {
					return err
				}
				defer rs.Close()
				for rs.Next() {
					var f found
					var kid int64
					if err := rs.Scan(&kid, &f.start, &f.seg, &f.data); err != nil {
						return err
					}
					n, ok := index[kid]
					if !ok { // a series of the hole of the run
						continue
					}
					f.n = n
					rows = append(rows, f)
				}
				return rs.Err()
			}()
			if err != nil {
				return err
			}
			from = to
		}
		slices.SortFunc(rows, func(a, b found) int {
			return cmp.Or(cmp.Compare(a.n, b.n), cmp.Compare(a.start, b.start), cmp.Compare(a.seg, b.seg))
		})
		for _, f := range rows {
			if err := fn(group[f.n], f.start, f.seg, f.data); err != nil {
				return err
			}
		}
	}
	return nil
}

// eachBlockOfKind calls fn with every block of a kind at a step that starts in
// [since, to]: one pass over the range of the file, which holds the blocks of
// all the kinds of the step, those of other kinds are skipped by their series id.
// data is valid until fn returns.
func eachBlockOfKind(ctx context.Context, db *sql.DB, kind string, step, since, to int64, fn func(SeriesBlock) error) error {
	names, err := seriesNamed(ctx, db, kind, "", "")
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return nil
	}
	lo, hi := names[0].id, names[0].id
	for _, n := range names {
		lo, hi = min(lo, n.id), max(hi, n.id)
	}
	// The ids of a kind are nearly consecutive: a dense range is indexed by id - lo (the position
	// in names, plus one; zero is an id that is not of the kind), a sparse one by a map.
	var dense []int32
	var keys map[int64]string
	if hi-lo < int64(4*len(names)) {
		dense = make([]int32, hi-lo+1)
		for i, n := range names {
			dense[n.id-lo] = int32(i + 1)
		}
	} else {
		keys = make(map[int64]string, len(names))
		for _, n := range names {
			keys[n.id] = n.key
		}
	}
	rows, err := db.QueryContext(ctx, kindBlocksSQL, step, since, to, lo, hi)
	if err != nil {
		return err
	}
	defer rows.Close()
	var data sql.RawBytes
	b := SeriesBlock{Step: int32(step)}
	var kid int64
	for rows.Next() {
		if err := rows.Scan(&kid, &b.Start, &data); err != nil {
			return err
		}
		var key string
		var ok bool
		if dense != nil {
			if i := kid - lo; i >= 0 && i < int64(len(dense)) && dense[i] != 0 {
				key, ok = names[dense[i]-1].key, true
			}
		} else {
			key, ok = keys[kid]
		}
		if !ok {
			continue
		}
		b.Key, b.Data = key, data
		if err := fn(b); err != nil {
			return err
		}
	}
	return rows.Err()
}
