package store

import (
	"context"
	"database/sql"
	"errors"
)

// States of a temporary log level of a Connect cluster. The first four are not rendered: the level is still to be put back (or the
// line is still to be looked at by a person, for changed and failed).
const (
	ConnectLogPreparing = "preparing"
	ConnectLogRunning   = "running"
	ConnectLogDone      = "done"
	ConnectLogChanged   = "changed"
	ConnectLogFailed    = "failed"
	ConnectLogAbandoned = "abandoned"
)

// ErrConnectLogBusy refuses a second temporary level on a logger that has one not rendered.
var ErrConnectLogBusy = errors.New("a temporary level of this logger is not rendered")

// ConnectLog is a log level of a Connect cluster changed for a while.
type ConnectLog struct {
	ID                 int64
	Cluster, Connect   string
	Logger             string
	Level, Before      string
	Addresses          string // hash of the sorted addresses, never an address
	Children           string // JSON {name: level}
	Author             string
	Audit, RevertAudit int64
	FromMs, DueMs      int64
	State              string
	EndedMs            int64
	Tries              int
	Error              string
	Rendered           string // JSON list of the names whose level was put back (written by ConnectLogRendered)
}

const connectLogColumns = `id, cluster, connect, logger, level, before, addresses, children, author, audit, revert_audit, from_ms, due_ms, state, ended_ms, tries, error, rendered`

func scanConnectLog(r interface{ Scan(...any) error }) (l ConnectLog, err error) {
	err = r.Scan(&l.ID, &l.Cluster, &l.Connect, &l.Logger, &l.Level, &l.Before, &l.Addresses, &l.Children, &l.Author, &l.Audit, &l.RevertAudit, &l.FromMs, &l.DueMs, &l.State, &l.EndedMs, &l.Tries, &l.Error, &l.Rendered)
	return
}

// TakeConnectLog writes the line `preparing`, before Connect is asked. A logger with a line not rendered refuses it
// (ErrConnectLogBusy): the check and the insert are one statement, so two takers cannot both pass.
func (s *Store) TakeConnectLog(ctx context.Context, l ConnectLog) (int64, error) {
	if l.FromMs == 0 {
		l.FromMs = s.clock.Now().UnixMilli()
	}
	r, err := s.Meta.ExecContext(ctx, `INSERT INTO connect_log(cluster, connect, logger, level, before, addresses, children, author, audit, from_ms, due_ms, state)
		SELECT ?,?,?,?,?,?,?,?,?,?,?,?
		WHERE NOT EXISTS (SELECT 1 FROM connect_log WHERE cluster = ? AND connect = ? AND logger = ? AND state IN (?,?,?,?))`,
		l.Cluster, l.Connect, l.Logger, l.Level, l.Before, l.Addresses, l.Children, l.Author, l.Audit, l.FromMs, l.DueMs, ConnectLogPreparing,
		l.Cluster, l.Connect, l.Logger, ConnectLogPreparing, ConnectLogRunning, ConnectLogChanged, ConnectLogFailed)
	if err != nil {
		return 0, err
	}
	if n, err := r.RowsAffected(); err != nil {
		return 0, err
	} else if n == 0 {
		return 0, ErrConnectLogBusy
	}
	return r.LastInsertId()
}

// UpdateConnectLog writes what moves in a line: its state, the end, the tries, the error, the entry of the return and the descendants.
func (s *Store) UpdateConnectLog(ctx context.Context, l ConnectLog) error {
	return updateConnectLogOn(ctx, s.Meta, l)
}

// ConnectLogRendered keeps the names whose level was put back (JSON list), alone: UpdateConnectLog does not write it. The caller gives a
// context that does not end with the turn, so that a write that Connect accepted is never left unrecorded.
func (s *Store) ConnectLogRendered(ctx context.Context, id int64, rendered string) error {
	r, err := s.Meta.ExecContext(ctx, `UPDATE connect_log SET rendered = ? WHERE id = ?`, rendered, id)
	if err != nil {
		return err
	}
	if n, err := r.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	return nil
}

func updateConnectLogOn(ctx context.Context, ex execer, l ConnectLog) error {
	r, err := ex.ExecContext(ctx, `UPDATE connect_log SET state = ?, ended_ms = ?, tries = ?, error = ?, revert_audit = ?, children = ? WHERE id = ?`,
		l.State, l.EndedMs, l.Tries, l.Error, l.RevertAudit, l.Children, l.ID)
	if err != nil {
		return err
	}
	if n, err := r.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ConnectLogBeginRevert writes the entry of the automatic return and its number in the line in one transaction: a line never holds
// the number of an entry that was not kept, nor an entry the line does not know. It gives the line with its RevertAudit.
func (s *Store) ConnectLogBeginRevert(ctx context.Context, l ConnectLog, actor, action, target string, details any) (ConnectLog, error) {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return l, err
	}
	defer tx.Rollback()
	id, err := s.auditBeginOn(ctx, tx, actor, action, target, details)
	if err != nil {
		return l, err
	}
	l.RevertAudit = id
	if err := updateConnectLogOn(ctx, tx, l); err != nil {
		return l, err
	}
	return l, tx.Commit()
}

// ConnectLogEndRevert finishes the entry of the return (one that was pruned is not an error) and writes the line in one transaction.
func (s *Store) ConnectLogEndRevert(ctx context.Context, l ConnectLog, action string, details any) error {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if l.RevertAudit != 0 {
		if err := s.auditFinishOn(ctx, tx, l.RevertAudit, action, details); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	if err := updateConnectLogOn(ctx, tx, l); err != nil {
		return err
	}
	return tx.Commit()
}

// ConnectLogByID gives one line.
func (s *Store) ConnectLogByID(ctx context.Context, id int64) (ConnectLog, error) {
	l, err := scanConnectLog(s.Meta.QueryRowContext(ctx, `SELECT `+connectLogColumns+` FROM connect_log WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return l, ErrNotFound
	}
	return l, err
}

// ConnectLogsNotRendered gives the lines whose level is still to be put back or looked at (preparing, running, changed, failed), oldest
// first, of a Connect cluster, or of every one when cluster is empty; logger narrows it to one logger.
func (s *Store) ConnectLogsNotRendered(ctx context.Context, cluster, connect, logger string) ([]ConnectLog, error) {
	var out []ConnectLog
	err := queryRows(ctx, s.Meta, `SELECT `+connectLogColumns+` FROM connect_log
		WHERE state IN (?,?,?,?) AND (? = '' OR cluster = ?) AND (? = '' OR connect = ?) AND (? = '' OR logger = ?) ORDER BY id`,
		[]any{ConnectLogPreparing, ConnectLogRunning, ConnectLogChanged, ConnectLogFailed, cluster, cluster, connect, connect, logger, logger}, func(r *sql.Rows) error {
			l, err := scanConnectLog(r)
			out = append(out, l)
			return err
		})
	return out, err
}

// ConnectLogsAbandonedSince gives the lines of a Connect cluster that were abandoned since a date (ms), oldest first: the level they
// posed may still be there, which the panel keeps saying for a while.
func (s *Store) ConnectLogsAbandonedSince(ctx context.Context, cluster, connect string, sinceMs int64) ([]ConnectLog, error) {
	var out []ConnectLog
	err := queryRows(ctx, s.Meta, `SELECT `+connectLogColumns+` FROM connect_log
		WHERE state = ? AND cluster = ? AND connect = ? AND ended_ms >= ? ORDER BY id`,
		[]any{ConnectLogAbandoned, cluster, connect, sinceMs}, func(r *sql.Rows) error {
			l, err := scanConnectLog(r)
			out = append(out, l)
			return err
		})
	return out, err
}
