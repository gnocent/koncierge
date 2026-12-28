package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// AuditEntry is one recorded action: who, when, what, on what, with which
// details (before/after values, parameters), as JSON.
type AuditEntry struct {
	ID      int64           `json:"id"`
	Ts      int64           `json:"ts"`
	Actor   string          `json:"actor"`
	Action  string          `json:"action"`
	Target  string          `json:"target,omitempty"`
	Details json.RawMessage `json:"details,omitempty"`
	// Nature and Family are what the page says of the entry (see ClassifyAudit); the routes that serve the new filters fill them.
	Nature string `json:"nature,omitempty"`
	Family string `json:"family,omitempty"`
	// Off says that the entry is outside the usual hours of its actor; absent when the actor is not judged or it was not asked.
	Off *bool `json:"off,omitempty"`
}

// Audit records an action. details is stored as JSON (nil: none).
func (s *Store) Audit(ctx context.Context, actor, action, target string, details any) error {
	return s.auditOn(ctx, s.Meta, actor, action, target, details)
}

// auditOn is Audit on a connection or a transaction, for the writes whose line of audit must
// share their transaction.
func (s *Store) auditOn(ctx context.Context, db interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, actor, action, target string, details any) error {
	var d any
	if details != nil {
		b, err := json.Marshal(details)
		if err != nil {
			return err
		}
		d = string(b)
	}
	_, err := db.ExecContext(ctx, `INSERT INTO audit(ts, actor, action, target, details) VALUES (?,?,?,?,?)`,
		s.clock.Now().UnixMilli(), actor, action, nullStr(target), d)
	return err
}

// AuditOf gives the newest entry of an action on an exact target; false when there is none (it may have been pruned).
func (s *Store) AuditOf(ctx context.Context, action, target string) (AuditEntry, bool, error) {
	var a AuditEntry
	var details string
	err := s.rdb.QueryRowContext(ctx, `SELECT id, ts, actor, action, coalesce(target, ''), coalesce(details, '') FROM audit WHERE action = ? AND target = ? ORDER BY id DESC LIMIT 1`,
		action, target).Scan(&a.ID, &a.Ts, &a.Actor, &a.Action, &a.Target, &details)
	if errors.Is(err, sql.ErrNoRows) {
		return a, false, nil
	}
	if err != nil {
		return a, false, err
	}
	if details != "" {
		a.Details = json.RawMessage(details)
	}
	return a, true, nil
}

// Trial is how the last try of a channel went, as the audit trail keeps it: neither its author nor the answer of the
// remote server.
type Trial struct {
	At         int64  `json:"at"`
	OK         bool   `json:"ok"`
	Reason     string `json:"reason,omitempty"`
	DurationMs int64  `json:"duration_ms"`
}

// LastTrials gives the newest try of each channel since since (ms), by channel.
func (s *Store) LastTrials(ctx context.Context, since int64) (map[string]Trial, error) {
	out := map[string]Trial{}
	err := queryRows(ctx, s.rdb, `SELECT coalesce(target, ''), ts, coalesce(details, '') FROM audit INDEXED BY audit_ts
		WHERE ts >= ? AND action = 'alert.test' ORDER BY ts, id`, []any{since}, func(r *sql.Rows) error {
		var channel, details string
		var t Trial
		if err := r.Scan(&channel, &t.At, &details); err != nil {
			return err
		}
		if json.Unmarshal([]byte(details), &t) == nil {
			out[channel] = t
		}
		return nil
	})
	return out, err
}

// MaxAuditPage bounds the limit of Audits.
const MaxAuditPage = 1000

// Audits returns up to limit entries, newest first, older than the entry
// whose ID is before (0: from the latest). The ID of the last entry
// returned is the cursor of the next page.
func (s *Store) Audits(ctx context.Context, limit int, before int64) ([]AuditEntry, error) {
	return s.AuditsOf(ctx, "", limit, before)
}

// AuditsOf is Audits on the targets starting with target (empty: all).
func (s *Store) AuditsOf(ctx context.Context, target string, limit int, before int64) ([]AuditEntry, error) {
	return s.AuditsIn(ctx, AuditScope{Prefix: target}, limit, before)
}

// AuditsOnTarget gives the entries dated from..to (ms) on exactly target or on one of the things under it (target/<x>), newest first,
// limit at most. A prefix would take the entries of orders-sink-v2 for those of orders-sink.
func (s *Store) AuditsOnTarget(ctx context.Context, target string, from, to int64, limit int) ([]AuditEntry, error) {
	if limit <= 0 || limit > MaxAuditPage {
		limit = MaxAuditPage
	}
	rows, err := s.rdb.QueryContext(ctx, `SELECT id, ts, actor, action, coalesce(target, ''), coalesce(details, '') FROM audit
		WHERE ts >= ? AND ts <= ? AND (target = ? OR coalesce(substr(target, 1, ?) = ?, 0)) ORDER BY id DESC LIMIT ?`,
		from, to, target, len(target)+1, target+"/", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var a AuditEntry
		var details string
		if err := rows.Scan(&a.ID, &a.Ts, &a.Actor, &a.Action, &a.Target, &details); err != nil {
			return nil, err
		}
		if details != "" {
			a.Details = json.RawMessage(details)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// AuditScope narrows the journal to the targets a person may read.
type AuditScope struct {
	// Prefix keeps the targets that start with it (empty: any).
	Prefix string
	// Only, when not nil, keeps the targets that start with one of its
	// prefixes: an empty list keeps none. Except drops those that start with
	// one of its prefixes.
	Only, Except []string
	// Platform, when not empty, keeps the entries of one platform access: the lines of its own door (platform.*, whose target
	// is its name) and the entries written for a person it spoke for (the "platform" key of their details). The entries for a
	// person stay in the scope above, and so do the lines of the door, unless Door is set: it narrows the scope, it never widens it.
	Platform string
	// Door, with Platform, reads the lines of the door of that access whatever the scope above says (they have no cluster, their
	// target is the name of the access). It is the one case where a scope is widened, for the super administrators and for the
	// lines of one access only (never with Prefix, which asks for a cluster).
	Door bool
}

// AuditsIn is Audits on the entries of a scope.
func (s *Store) AuditsIn(ctx context.Context, sc AuditScope, limit int, before int64) ([]AuditEntry, error) {
	if limit <= 0 || limit > MaxAuditPage {
		limit = MaxAuditPage
	}
	q := `SELECT id, ts, actor, action, coalesce(target, ''), coalesce(details, '') FROM audit WHERE 1=1`
	where, args := scopeWhere(sc)
	q += where
	if before > 0 {
		q += ` AND id < ?`
		args = append(args, before)
	}
	rows, err := s.rdb.QueryContext(ctx, q+` ORDER BY id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var a AuditEntry
		var details string
		if err := rows.Scan(&a.ID, &a.Ts, &a.Actor, &a.Action, &a.Target, &details); err != nil {
			return nil, err
		}
		if details != "" {
			a.Details = json.RawMessage(details)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// AuditByID returns one entry, ErrNotFound when it is gone.
func (s *Store) AuditByID(ctx context.Context, id int64) (AuditEntry, error) {
	var a AuditEntry
	var details string
	err := s.rdb.QueryRowContext(ctx, `SELECT id, ts, actor, action, coalesce(target, ''), coalesce(details, '') FROM audit WHERE id = ?`, id).
		Scan(&a.ID, &a.Ts, &a.Actor, &a.Action, &a.Target, &details)
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	if details != "" {
		a.Details = json.RawMessage(details)
	}
	return a, err
}

// PruneAudit removes the entries older than beforeMs and returns how many went.
// The journal of the alerts keeps the same time.
func (s *Store) PruneAudit(ctx context.Context, beforeMs int64) (int64, error) {
	res, err := s.Meta.ExecContext(ctx, `DELETE FROM audit WHERE ts < ?`, beforeMs)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	_, err = s.Meta.ExecContext(ctx, `DELETE FROM alert_event WHERE ts < ?`, beforeMs)
	return n, err
}
