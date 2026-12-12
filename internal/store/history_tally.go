package store

import (
	"context"
	"database/sql"
	"strings"
)

// EventTally is the count of the events of a window, by type, and by subject for the types asked for.
type EventTally struct {
	ByType    map[string]int            `json:"by_type"`
	BySubject map[string]map[string]int `json:"by_subject,omitempty"` // type, then subject
}

// EventTally counts the events whose span [ts_lo, ts_hi] meets [from, to] (ts_lo absent: ts_hi alone), in the weeks and in the
// archive. The reading goes up to until (at least to): an event seen only after the window, whose last old state is inside it,
// is one of the window. Only the types of bySubject are counted by subject.
func (h *History) EventTally(ctx context.Context, from, to, until int64, bySubject []string) (EventTally, error) {
	if until < to {
		until = to
	}
	sources, err := h.eventSources(ctx, from, until)
	if err != nil {
		return EventTally{}, err
	}
	out := EventTally{ByType: map[string]int{}}
	for _, src := range sources {
		q := `SELECT type, count(*) FROM ` + src.table + ` WHERE ts_hi >= ? AND ts_hi <= ? AND coalesce(ts_lo, ts_hi) <= ?` + src.cond + ` GROUP BY type`
		args := append([]any{from, until, to}, src.args...)
		err := queryRows(ctx, src.db, q, args, func(r *sql.Rows) error {
			var t string
			var n int
			if err := r.Scan(&t, &n); err != nil {
				return err
			}
			out.ByType[t] += n
			return nil
		})
		if err != nil {
			return EventTally{}, err
		}
		if len(bySubject) == 0 {
			continue
		}
		q = `SELECT type, subject, count(*) FROM ` + src.table + ` WHERE ts_hi >= ? AND ts_hi <= ? AND coalesce(ts_lo, ts_hi) <= ?` + src.cond +
			` AND type IN (?` + strings.Repeat(",?", len(bySubject)-1) + `) GROUP BY type, subject`
		args = append([]any{from, until, to}, src.args...)
		for _, t := range bySubject {
			args = append(args, t)
		}
		if out.BySubject == nil {
			out.BySubject = map[string]map[string]int{}
		}
		err = queryRows(ctx, src.db, q, args, func(r *sql.Rows) error {
			var t, s string
			var n int
			if err := r.Scan(&t, &s, &n); err != nil {
				return err
			}
			if out.BySubject[t] == nil {
				out.BySubject[t] = map[string]int{}
			}
			out.BySubject[t][s] += n
			return nil
		})
		if err != nil {
			return EventTally{}, err
		}
	}
	return out, nil
}
