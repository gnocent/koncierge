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
	cond, condArgs := f.where()
	textCond, textArgs := f.textWhere()
	byType := map[string]int{}
	total := 0
	for _, src := range sources {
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
	cond, condArgs := f.where()
	textCond, textArgs := f.textWhere()
	in := `(?` + strings.Repeat(",?", len(perPartitionEvents)-1) + `)`
	byType := map[string]int{}
	total := 0
	for _, src := range sources {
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
	cond, condArgs := f.where()
	textCond, textArgs := f.textWhere()
	out := map[int64]map[string]int{}
	for _, src := range sources {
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
