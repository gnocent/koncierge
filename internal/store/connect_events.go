package store

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"strings"
)

// OldestEvent gives the date (ts_hi) of the oldest event that a filter keeps, in the weeks and in the archive; false when
// there is none. It is how far back a family of events goes: the history of Connect does not exist before its oldest one.
func (h *History) OldestEvent(ctx context.Context, f EventFilter) (int64, bool, error) {
	sources, err := h.eventSources(ctx, 0, math.MaxInt64/2)
	if err != nil {
		return 0, false, err
	}
	cond, condArgs := f.where()
	// The sources come newest first: the oldest event is in the last one that has any.
	for i := len(sources) - 1; i >= 0; i-- {
		src := sources[i]
		var at sql.NullInt64
		args := append(append([]any{0, int64(math.MaxInt64 / 2)}, src.args...), condArgs...)
		q := `SELECT min(ts_hi) FROM ` + src.table + ` WHERE ts_hi >= ? AND ts_hi <= ?` + src.cond + cond
		if err := src.db.QueryRowContext(ctx, q, args...).Scan(&at); err != nil {
			return 0, false, err
		}
		if at.Valid {
			return at.Int64, true, nil
		}
	}
	return 0, false, nil
}

// ConnectStateOf gives what is kept of one connector of a Connect cluster; false when nothing is.
func (h *History) ConnectStateOf(ctx context.Context, connect, name string) (ConnectState, bool, error) {
	s := ConnectState{Connect: connect, Name: name}
	var created int
	err := h.marks.QueryRowContext(ctx, `SELECT first_ms, created, first_state, at_ms, wall_ms, state, config, trace_day, traces, recovered_ms
		FROM connector_state WHERE connect = ? AND name = ?`, connect, name).
		Scan(&s.FirstMs, &created, &s.FirstState, &s.AtMs, &s.WallMs, &s.State, &s.Config, &s.TraceDay, &s.Traces, &s.RecoveredMs)
	if errors.Is(err, sql.ErrNoRows) {
		return s, false, nil
	}
	s.Created = created != 0
	return s, err == nil, err
}

// ConnectReadOf gives the readings of a Connect cluster; false before its first one.
func (h *History) ConnectReadOf(ctx context.Context, connect string) (ConnectRead, bool, error) {
	r := ConnectRead{Connect: connect}
	err := h.marks.QueryRowContext(ctx, `SELECT since_ms, ok_ms, down_ms FROM connect_read WHERE connect = ?`, connect).Scan(&r.SinceMs, &r.OkMs, &r.DownMs)
	if errors.Is(err, sql.ErrNoRows) {
		return r, false, nil
	}
	return r, err == nil, err
}

// CountEventsBySubject counts, by subject, the events of the types in [from, to] whose subject starts with prefix, in the weeks
// that are kept (the archive, which keeps no more than the journal does, is not read: it is for a long look, and this is for a list).
func (h *History) CountEventsBySubject(ctx context.Context, from, to int64, types []string, prefix string) (map[string]int, error) {
	sources, err := h.eventSources(ctx, from, to)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, src := range sources {
		if src.table != "event" || len(types) == 0 {
			continue
		}
		args := []any{from, to, len(prefix), prefix}
		q := `SELECT subject, count(*) FROM event WHERE ts_hi >= ? AND ts_hi <= ? AND substr(subject, 1, ?) = ? AND type IN (?` + strings.Repeat(",?", len(types)-1) + `) GROUP BY subject`
		for _, t := range types {
			args = append(args, t)
		}
		err := queryRows(ctx, src.db, q, args, func(r *sql.Rows) error {
			var subject string
			var n int
			if err := r.Scan(&subject, &n); err != nil {
				return err
			}
			out[subject] += n
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
