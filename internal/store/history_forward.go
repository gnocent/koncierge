package store

import (
	"context"
	"database/sql"
)

// Forward is a page of the journal read forward.
type Forward struct {
	// Events are the events that follow the cursor, oldest first, by (ts_hi, id).
	Events []Event
	// Settled is the date up to which the journal was complete before the page
	// was read: a capture at or before it was wholly written, so no event will
	// appear at or before it. A reader that has read to the end of the journal
	// may move its cursor there across an idle stretch.
	Settled int64
	// Gap says that the cursor stands in a week that is gone while a later week
	// exists: retention removed events that were never read, and how many is no
	// longer known.
	Gap bool
}

// EventsAfter lists up to limit events that follow the cursor in the order of the
// journal, (ts_hi, id), oldest first. The pair is the only order: an id belongs
// to the file of its week, and a capture may write tens of thousands of events
// at one date, so a page may end inside them. The zero cursor reads from the
// start.
func (h *History) EventsAfter(ctx context.Context, after EventCursor, limit int) (Forward, error) {
	if limit <= 0 {
		limit = defaultEventPage
	}
	// Read before the events: a capture written between the two is read by the
	// next page, not skipped by a cursor that moves to this date.
	f := Forward{Events: []Event{}, Settled: h.lastSeen.Load()}
	weeks := h.weekList()
	if after.TS > 0 {
		home := WeekOf(after.TS).FromMs
		present, later := false, false
		for _, wk := range weeks {
			present = present || wk.FromMs == home
			later = later || wk.FromMs > home
		}
		f.Gap = !present && later
	}
	for _, wk := range weeks {
		if wk.ToMs <= after.TS {
			continue // wholly before the cursor
		}
		d, err := h.week(ctx, wk, false)
		if err != nil {
			return f, err
		}
		if d == nil {
			continue // removed since the list was taken: the next page will say it
		}
		ts, id := wk.FromMs, int64(0)
		if after.TS >= wk.FromMs {
			ts, id = after.TS, after.ID
		}
		if f.Events, err = d.eventsAfter(ctx, ts, id, limit, f.Events); err != nil {
			return f, err
		}
		if len(f.Events) >= limit {
			break
		}
	}
	return f, nil
}

// eventsAfter appends to out the events of the week that follow (ts, id), up to
// limit events in all. It reads one date at a time, in the order of the ids: the
// index of the dates gives the next date at once, where ordering the whole rest
// of the week by (ts_hi, id) for each page would sort it again every time.
func (d *weekDB) eventsAfter(ctx context.Context, ts, id int64, limit int, out []Event) ([]Event, error) {
	for len(out) < limit {
		err := queryRows(ctx, d.r, `SELECT id, coalesce(ts_lo, 0), ts_hi, type, severity, subject, coalesce(details_json, '') FROM event
			WHERE ts_hi = ? AND id > ? ORDER BY id LIMIT ?`, []any{ts, id, limit - len(out)}, func(r *sql.Rows) error {
			var e Event
			var details string
			if err := r.Scan(&e.ID, &e.TsLo, &e.TsHi, &e.Type, &e.Severity, &e.Subject, &details); err != nil {
				return err
			}
			e.Details = readDetails(e.Type, details)
			out = append(out, e)
			return nil
		})
		if err != nil || len(out) >= limit {
			return out, err
		}
		var next sql.NullInt64
		if err := d.r.QueryRowContext(ctx, `SELECT min(ts_hi) FROM event WHERE ts_hi > ?`, ts).Scan(&next); err != nil {
			return out, err
		}
		if !next.Valid {
			return out, nil
		}
		ts, id = next.Int64, 0
	}
	return out, nil
}
