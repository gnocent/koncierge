package store

import (
	"context"
	"encoding/json"
)

// AuditBegin records an action that has not happened yet and returns the identifier of its entry: for
// what writes outside, the entry exists before the write, and carries its number to it. AuditFinish
// completes it. Unlike Audit, an error is the caller's to act on.
func (s *Store) AuditBegin(ctx context.Context, actor, action, target string, details any) (int64, error) {
	return s.auditBeginOn(ctx, s.Meta, actor, action, target, details)
}

func (s *Store) auditBeginOn(ctx context.Context, ex execer, actor, action, target string, details any) (int64, error) {
	var d any
	if details != nil {
		b, err := json.Marshal(details)
		if err != nil {
			return 0, err
		}
		d = string(b)
	}
	res, err := ex.ExecContext(ctx, `INSERT INTO audit(ts, actor, action, target, details) VALUES (?,?,?,?,?)`,
		s.clock.Now().UnixMilli(), actor, action, nullStr(target), d)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// AuditFinish gives an entry that AuditBegin wrote its final action and its details: the result. It
// is the one change that an entry of the journal ever takes, and it says ErrNotFound when the entry
// is gone (pruned meanwhile). The details of the end are merged into those of the beginning (json_patch, RFC 7396): a key
// of the end replaces the one of the beginning, a key that the end lacks is kept (the way in of the caller: platform, token),
// and a key that must go is written null in the end. Details of the end that are not an object replace the others;
// no details at the end keep those of the beginning.
func (s *Store) AuditFinish(ctx context.Context, id int64, action string, details any) error {
	return s.auditFinishOn(ctx, s.Meta, id, action, details)
}

func (s *Store) auditFinishOn(ctx context.Context, ex execer, id int64, action string, details any) error {
	var d any
	if details != nil {
		b, err := json.Marshal(details)
		if err != nil {
			return err
		}
		d = string(b)
	}
	res, err := ex.ExecContext(ctx, `UPDATE audit SET action = ?, details = CASE
		WHEN ? IS NULL THEN details
		WHEN details IS NULL OR NOT json_valid(details) THEN ?
		ELSE json_patch(details, ?) END WHERE id = ?`, action, d, d, d, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}
