package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// What the export reads from meta.db: the audit trail and the phases of the
// alerts, forward by id, and the place each target has reached. Both tables only
// grow by their end and only lose their oldest rows, so a gap in the ids after a
// cursor is what retention removed.

// AlertEvent is a phase of an alert, as it was journaled when it was due.
type AlertEvent struct {
	ID      int64
	Ts      int64
	Cluster string
	Payload json.RawMessage // the notification
}

// AuditsAfter lists the entries that follow the entry id after, oldest first.
func (s *Store) AuditsAfter(ctx context.Context, after int64, limit int) ([]AuditEntry, error) {
	var out []AuditEntry
	err := queryRows(ctx, s.rdb, `SELECT id, ts, actor, action, coalesce(target, ''), coalesce(details, '') FROM audit WHERE id > ? ORDER BY id LIMIT ?`,
		[]any{after, limit}, func(r *sql.Rows) error {
			var a AuditEntry
			var details string
			if err := r.Scan(&a.ID, &a.Ts, &a.Actor, &a.Action, &a.Target, &details); err != nil {
				return err
			}
			if details != "" {
				a.Details = json.RawMessage(details)
			}
			out = append(out, a)
			return nil
		})
	return out, err
}

// AlertEventsAfter lists the phases that follow the phase id after, oldest first.
func (s *Store) AlertEventsAfter(ctx context.Context, after int64, limit int) ([]AlertEvent, error) {
	var out []AlertEvent
	err := queryRows(ctx, s.rdb, `SELECT id, ts, cluster, payload FROM alert_event WHERE id > ? ORDER BY id LIMIT ?`,
		[]any{after, limit}, func(r *sql.Rows) error {
			var e AlertEvent
			var payload string
			if err := r.Scan(&e.ID, &e.Ts, &e.Cluster, &payload); err != nil {
				return err
			}
			e.Payload = json.RawMessage(payload)
			out = append(out, e)
			return nil
		})
	return out, err
}

// The tables that are read forward by id.
const (
	tableAudit      = "audit"
	tableAlertEvent = "alert_event"
)

// idBefore gives the id after which every row dated ts (ms) or later stands: the
// last row dated before ts or, with none, the id just before the first row or,
// with a table that retention emptied, the last id it gave (its ids never start
// again), 0 for a table that never held a row.
func (s *Store) idBefore(ctx context.Context, table string, ts int64) (int64, error) {
	var id int64
	err := s.rdb.QueryRowContext(ctx, `SELECT coalesce((SELECT max(id) FROM `+table+` WHERE ts < ?), (SELECT min(id) - 1 FROM `+table+`),
		(SELECT seq FROM sqlite_sequence WHERE name = ?), 0)`, ts, table).Scan(&id)
	return id, err
}

// AuditBefore gives the id after which every entry dated ts (ms) or later stands.
func (s *Store) AuditBefore(ctx context.Context, ts int64) (int64, error) {
	return s.idBefore(ctx, tableAudit, ts)
}

// AlertEventBefore gives the id after which every phase dated ts (ms) or later stands.
func (s *Store) AlertEventBefore(ctx context.Context, ts int64) (int64, error) {
	return s.idBefore(ctx, tableAlertEvent, ts)
}

// ExportCursor gives the place a target has reached in a stream of events, false
// when it has none.
func (s *Store) ExportCursor(ctx context.Context, target, stream string) (ts, id int64, ok bool, err error) {
	err = s.rdb.QueryRowContext(ctx, `SELECT ts, id FROM export_cursor WHERE target = ? AND stream = ?`, target, stream).Scan(&ts, &id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, false, nil
	}
	return ts, id, err == nil, err
}

// SaveExportCursor keeps the place a target has reached in a stream of events.
func (s *Store) SaveExportCursor(ctx context.Context, target, stream string, ts, id int64) error {
	_, err := s.Meta.ExecContext(ctx, `INSERT INTO export_cursor(target, stream, ts, id) VALUES (?,?,?,?)
		ON CONFLICT(target, stream) DO UPDATE SET ts = excluded.ts, id = excluded.id`, target, stream, ts, id)
	return err
}
