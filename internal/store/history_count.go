package store

import (
	"context"
	"database/sql"
	"strings"
)

// CountEvents counts the events of [from, to] (ts_hi) that the filter keeps, in the weeks and the archive that hold them,
// without reading their details: the total, and by type. It is the count that SearchEvents would list.
func (h *History) CountEvents(ctx context.Context, from, to int64, f EventFilter) (int, map[string]int, error) {
	sources, err := h.eventSources(ctx, from, to)
	if err != nil {
		return 0, nil, err
	}
	textCond, textArgs := f.textWhere()
	byType := map[string]int{}
	total := 0
	for _, src := range sources {
		cond, condArgs := f.whereIn(src.week)
		args := append(append(append([]any{from, to}, src.args...), condArgs...), textArgs...)
		q := `SELECT type, count(*) FROM ` + src.table + ` WHERE ts_hi >= ? AND ts_hi <= ?` + src.cond + cond + textCond + ` GROUP BY type`
		err := queryRows(ctx, src.db, q, args, func(r *sql.Rows) error {
			var typ string
			var n int
			if err := r.Scan(&typ, &n); err != nil {
				return err
			}
			byType[typ] += n
			total += n
			return nil
		})
		if err != nil {
			return 0, nil, err
		}
	}
	return total, byType, nil
}

// CountEventFacts counts what happened, not the lines that tell it, of [from, to] (ts_hi) under the filter: one fact is a type,
// an object and a second. The partitions of a topic are one object for the types told for one partition (perPartitionEvents),
// so 500 replicas_changed of a topic at one date are 1 fact, and 2 at two dates are 2. Same arguments and results as CountEvents.
func (h *History) CountEventFacts(ctx context.Context, from, to int64, f EventFilter) (int, map[string]int, error) {
	sources, err := h.eventSources(ctx, from, to)
	if err != nil {
		return 0, nil, err
	}
	textCond, textArgs := f.textWhere()
	in := `(?` + strings.Repeat(",?", len(perPartitionEvents)-1) + `)`
	byType := map[string]int{}
	total := 0
	for _, src := range sources {
		cond, condArgs := f.whereIn(src.week)
		args := []any{}
		for _, t := range perPartitionEvents {
			args = append(args, t)
		}
		args = append(append(append(append(args, from, to), src.args...), condArgs...), textArgs...)
		q := `SELECT type, count(*) FROM (SELECT DISTINCT type, CASE WHEN type IN ` + in + ` AND instr(subject, '/') > 0 THEN substr(subject, 1, instr(subject, '/') - 1) ELSE subject END AS base, ts_hi / 1000 AS second FROM ` +
			src.table + ` WHERE ts_hi >= ? AND ts_hi <= ?` + src.cond + cond + textCond + `) GROUP BY type`
		err := queryRows(ctx, src.db, q, args, func(r *sql.Rows) error {
			var typ string
			var n int
			if err := r.Scan(&typ, &n); err != nil {
				return err
			}
			byType[typ] += n
			total += n
			return nil
		})
		if err != nil {
			return 0, nil, err
		}
	}
	return total, byType, nil
}

// CountEventColumns counts the events of [from, to] (ts_hi) that the filter keeps by column of width ms (the start of the
// column, then the type), without reading their details: the same events as CountEvents, laid out for the strip of time.
func (h *History) CountEventColumns(ctx context.Context, from, to int64, f EventFilter, width, offset int64) (map[int64]map[string]int, error) {
	sources, err := h.eventSources(ctx, from, to)
	if err != nil {
		return nil, err
	}
	textCond, textArgs := f.textWhere()
	out := map[int64]map[string]int{}
	for _, src := range sources {
		cond, condArgs := f.whereIn(src.week)
		args := append(append(append([]any{offset, width, width, offset, from, to}, src.args...), condArgs...), textArgs...)
		q := `SELECT ((ts_hi + ?) / ?) * ? - ?, type, count(*) FROM ` + src.table + ` WHERE ts_hi >= ? AND ts_hi <= ?` + src.cond + cond + textCond + ` GROUP BY 1, 2`
		err := queryRows(ctx, src.db, q, args, func(r *sql.Rows) error {
			var start int64
			var typ string
			var n int
			if err := r.Scan(&start, &typ, &n); err != nil {
				return err
			}
			if out[start] == nil {
				out[start] = map[string]int{}
			}
			out[start][typ] += n
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// EventCells is CountEventColumns told by severity as well: the start of the column, then the type, then the severity.
func (h *History) EventCells(ctx context.Context, from, to int64, f EventFilter, width, offset int64) (map[int64]map[string]map[string]int, error) {
	sources, err := h.eventSources(ctx, from, to)
	if err != nil {
		return nil, err
	}
	textCond, textArgs := f.textWhere()
	out := map[int64]map[string]map[string]int{}
	for _, src := range sources {
		cond, condArgs := f.whereIn(src.week)
		args := append(append(append([]any{offset, width, width, offset, from, to}, src.args...), condArgs...), textArgs...)
		q := `SELECT ((ts_hi + ?) / ?) * ? - ?, type, severity, count(*) FROM ` + src.table + ` WHERE ts_hi >= ? AND ts_hi <= ?` + src.cond + cond + textCond + ` GROUP BY 1, type, severity`
		err := queryRows(ctx, src.db, q, args, func(r *sql.Rows) error {
			var start int64
			var typ, sev string
			var n int
			if err := r.Scan(&start, &typ, &sev, &n); err != nil {
				return err
			}
			if out[start] == nil {
				out[start] = map[string]map[string]int{}
			}
			if out[start][typ] == nil {
				out[start][typ] = map[string]int{}
			}
			out[start][typ][sev] += n
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// EventObject is how many events of one type one object had, and when the first one.
type EventObject struct {
	Count int
	First int64
}

// CountEventObjects adds to into, keyed by type then object, the events of [from, to] (ts_hi) that the filter keeps. The
// partitions of a topic are one object for the types told for one partition.
func (h *History) CountEventObjects(ctx context.Context, from, to int64, f EventFilter, into map[[2]string]EventObject) error {
	sources, err := h.eventSources(ctx, from, to)
	if err != nil {
		return err
	}
	textCond, textArgs := f.textWhere()
	in := `(?` + strings.Repeat(",?", len(perPartitionEvents)-1) + `)`
	for _, src := range sources {
		cond, condArgs := f.whereIn(src.week)
		args := []any{}
		for _, t := range perPartitionEvents {
			args = append(args, t)
		}
		args = append(append(append(append(args, from, to), src.args...), condArgs...), textArgs...)
		q := `SELECT type, base, min(ts_hi), count(*) FROM (SELECT type, CASE WHEN type IN ` + in + ` AND instr(subject, '/') > 0 THEN substr(subject, 1, instr(subject, '/') - 1) ELSE subject END AS base, ts_hi FROM ` +
			src.table + ` WHERE ts_hi >= ? AND ts_hi <= ?` + src.cond + cond + textCond + `) GROUP BY type, base`
		err := queryRows(ctx, src.db, q, args, func(r *sql.Rows) error {
			var key [2]string
			var first int64
			var n int
			if err := r.Scan(&key[0], &key[1], &first, &n); err != nil {
				return err
			}
			o := into[key]
			if o.Count == 0 || first < o.First {
				o.First = first
			}
			o.Count += n
			into[key] = o
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
