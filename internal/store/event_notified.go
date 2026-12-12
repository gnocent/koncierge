package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// The place the tracker of alerts.events has reached in the journal of a cluster is kept in
// export_cursor, under this target and the ID of the cluster as the stream: a cursor of its own,
// not the one of an export.
const eventsTarget = "alert-events"

// EventsCursor gives the place the alerts on events have reached in the journal of a cluster:
// every event up to it was dealt with. False when they have none (the first start).
func (s *Store) EventsCursor(ctx context.Context, cluster string) (EventCursor, bool, error) {
	ts, id, ok, err := s.ExportCursor(ctx, eventsTarget, cluster)
	return EventCursor{TS: ts, ID: id}, ok, err
}

// SaveEventsCursor keeps the place the alerts on events have reached in the journal of a cluster.
func (s *Store) SaveEventsCursor(ctx context.Context, cluster string, c EventCursor) error {
	return s.SaveExportCursor(ctx, eventsTarget, cluster, c.TS, c.ID)
}

// Notified says that an event of the journal woke a rule of alerts.events: which rule, and the
// channels the notification was queued to (webhook, mail, team:<team>:webhook...).
type Notified struct {
	Rule     string   `json:"rule"`
	Channels []string `json:"channels"`
}

// NotifyEvents is Notify for the notification of a batch of events of a rule, and the record of
// each of those events as notified (event_notified), in the same transaction: a stop between the
// two would send the batch again, or tell the journal of a notification that was never queued.
func (s *Store) NotifyEvents(ctx context.Context, cluster string, channels []string, payload []byte, at int64, rule string, events []Event) error {
	chans, err := json.Marshal(append([]string{}, channels...))
	if err != nil {
		return err
	}
	return s.notify(ctx, cluster, channels, payload, at, func(tx *sql.Tx) error {
		stmt, err := tx.PrepareContext(ctx, `INSERT OR REPLACE INTO event_notified(cluster, ts, event_id, rule, channels, at, type, own) VALUES (?,?,?,?,?,?,?,?)`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, ev := range events {
			if _, err := stmt.ExecContext(ctx, cluster, ev.TsHi, ev.ID, rule, string(chans), at, ev.Type, ev.TsLo == ev.TsHi); err != nil {
				return err
			}
		}
		return nil
	})
}

// EventWasNotified says whether an event of the journal already woke a rule.
func (s *Store) EventWasNotified(ctx context.Context, cluster string, ev Event, rule string) (bool, error) {
	var one int
	err := s.rdb.QueryRowContext(ctx, `SELECT 1 FROM event_notified WHERE cluster = ? AND ts = ? AND event_id = ? AND rule = ?`,
		cluster, ev.TsHi, ev.ID, rule).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// EventKey names an event of the journal of a cluster: its date and its id, the pair that orders it.
type EventKey struct{ TS, ID int64 }

// NotifiedBetween gives what notified, for the events of a cluster dated within [from, to] (ms): by
// event, the rules and their channels, in the order the rules were queued.
func (s *Store) NotifiedBetween(ctx context.Context, cluster string, from, to int64) (map[EventKey][]Notified, error) {
	out := map[EventKey][]Notified{}
	err := queryRows(ctx, s.rdb, `SELECT ts, event_id, rule, channels FROM event_notified WHERE cluster = ? AND ts BETWEEN ? AND ? ORDER BY at, rule`,
		[]any{cluster, from, to}, func(r *sql.Rows) error {
			var k EventKey
			var n Notified
			var chans string
			if err := r.Scan(&k.TS, &k.ID, &n.Rule, &chans); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(chans), &n.Channels); err != nil {
				n.Channels = strings.Split(chans, ",")
			}
			out[k] = append(out[k], n)
			return nil
		})
	return out, err
}

// NotifiedEvent is one rule's notification for one event, with what a line of the summed-up journal
// is told apart by: the type and the kind of date.
type NotifiedEvent struct {
	TS       int64
	Type     string
	Own      bool // the event carries its own date (ts_lo = ts_hi)
	Rule     string
	Channels []string
}

// NotifiedEvents is NotifiedBetween for the lines that sum up events: one row for each event and rule.
func (s *Store) NotifiedEvents(ctx context.Context, cluster string, from, to int64) ([]NotifiedEvent, error) {
	var out []NotifiedEvent
	err := queryRows(ctx, s.rdb, `SELECT ts, type, own, rule, channels FROM event_notified WHERE cluster = ? AND ts BETWEEN ? AND ? ORDER BY at, rule`,
		[]any{cluster, from, to}, func(r *sql.Rows) error {
			var n NotifiedEvent
			var chans string
			if err := r.Scan(&n.TS, &n.Type, &n.Own, &n.Rule, &chans); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(chans), &n.Channels); err != nil {
				n.Channels = strings.Split(chans, ",")
			}
			out = append(out, n)
			return nil
		})
	return out, err
}

// PruneEventNotified forgets what notified for the events of a cluster dated before a date (ms):
// the journal no longer holds them.
func (s *Store) PruneEventNotified(ctx context.Context, cluster string, before int64) error {
	_, err := s.Meta.ExecContext(ctx, `DELETE FROM event_notified WHERE cluster = ? AND ts < ?`, cluster, before)
	return err
}

// LastEvent gives the place of the last event of the journal, false when it holds none. A reader
// that starts there reads what is written after, and nothing of what is already written.
func (h *History) LastEvent(ctx context.Context) (EventCursor, bool, error) {
	weeks := h.weekList()
	for i := len(weeks) - 1; i >= 0; i-- {
		d, err := h.week(ctx, weeks[i], false)
		if err != nil {
			return EventCursor{}, false, err
		}
		if d == nil {
			continue
		}
		var ts sql.NullInt64
		if err := d.r.QueryRowContext(ctx, `SELECT max(ts_hi) FROM event`).Scan(&ts); err != nil {
			return EventCursor{}, false, err
		}
		if !ts.Valid {
			continue
		}
		var id int64
		if err := d.r.QueryRowContext(ctx, `SELECT max(id) FROM event WHERE ts_hi = ?`, ts.Int64).Scan(&id); err != nil {
			return EventCursor{}, false, err
		}
		return EventCursor{TS: ts.Int64, ID: id}, true, nil
	}
	return EventCursor{}, false, nil
}

// JournalStart is the date (ms) where the journal begins: the oldest week, or the oldest event of the archive when it
// goes back further (history_archive.go), 0 for an empty one. What notified for the events of the archive is kept as
// long as they are.
func (h *History) JournalStart() int64 {
	var start int64
	if weeks := h.weekList(); len(weeks) > 0 {
		start = weeks[0].FromMs
	}
	var oldest sql.NullInt64
	if err := h.marks.QueryRowContext(context.Background(), `SELECT min(ts_hi) FROM event_archive`).Scan(&oldest); err == nil && oldest.Valid && (start == 0 || oldest.Int64 < start) {
		start = oldest.Int64
	}
	return start
}
