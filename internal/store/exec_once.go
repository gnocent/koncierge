package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// States of an execution token (see ExecToken).
const (
	ExecStarted = "started"
	ExecDone    = "done"
	ExecFailed  = "failed"
	ExecUnknown = "unknown"
)

// ErrTokenUsed is what AuditBeginOnce says of a token that an earlier call consumed.
var ErrTokenUsed = errors.New("the execution token was consumed already")

// execTokenKeep is how long a consumed token is kept to answer a second call: well past its life.
const execTokenKeep = 7 * 24 * time.Hour

// ExecToken is what a consumed execution token recorded: the entry of the journal that the run completes, and
// how it ended. The token itself is not kept, only its hash.
type ExecToken struct {
	ID      string
	Cluster string
	Actor   string
	AuditID int64
	State   string
	// Result is the answer of a run that is done (JSON), or the error of one that failed.
	Result string
}

// AuditBeginOnce is AuditBegin that consumes an execution token in the same write: both rows or neither. A token
// that was consumed already gives ErrTokenUsed and writes nothing, so that what it stands for runs once.
func (s *Store) AuditBeginOnce(ctx context.Context, actor, action, target string, details any, token, cluster string) (int64, error) {
	return s.auditBeginOnce(ctx, actor, action, target, details, token, cluster, nil, nil)
}

// AuditBeginOnceDraft is AuditBeginOnce for the send of a composed message: the reading of the preview is taken back from the draft in the
// same write, and only when the draft still holds that very token (seen). A draft that was previewed again since, or that is gone, gives
// ErrStale and nothing is written: of two calls that read the same draft, one sends.
//
// The line of the log (line, nil: none) goes in sending in the same write, once the draft is seen to have no line that did not fail
// (ErrAlreadySent otherwise): between the token and the line there is no gap in which a second send, or a write of the draft, could pass.
// line.ID, Audit, At and State are set.
func (s *Store) AuditBeginOnceDraft(ctx context.Context, actor, action, target string, details any, token, cluster string, draft int64, seen string, line *MessageSent) (int64, error) {
	return s.auditBeginOnce(ctx, actor, action, target, details, token, cluster, func(tx *sql.Tx) error {
		var sent bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM message_sent WHERE draft = ? AND state <> 'failed')`, draft).Scan(&sent); err != nil {
			return err
		}
		if sent {
			return ErrAlreadySent
		}
		res, err := tx.ExecContext(ctx, `UPDATE message_draft SET seen_token = '' WHERE id = ? AND seen_token = ? AND seen_token <> ''`, draft, seen)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrStale
		}
		return nil
	}, func(tx *sql.Tx, audit int64) error {
		if line == nil {
			return nil
		}
		line.Audit = audit
		return s.insertMessageSent(ctx, tx, line)
	})
}

func (s *Store) auditBeginOnce(ctx context.Context, actor, action, target string, details any, token, cluster string, guard func(*sql.Tx) error, after func(*sql.Tx, int64) error) (int64, error) {
	var d any
	if details != nil {
		b, err := json.Marshal(details)
		if err != nil {
			return 0, err
		}
		d = string(b)
	}
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if guard != nil {
		if err := guard(tx); err != nil {
			return 0, err
		}
	}
	now := s.clock.Now().UnixMilli()
	res, err := tx.ExecContext(ctx, `INSERT INTO audit(ts, actor, action, target, details) VALUES (?,?,?,?,?)`, now, actor, action, nullStr(target), d)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	ins, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO exec_token(id, cluster, actor, audit_id, state, created_ms) VALUES (?,?,?,?,?,?)`, token, cluster, actor, id, ExecStarted, now)
	if err != nil {
		return 0, err
	}
	if n, err := ins.RowsAffected(); err != nil {
		return 0, err
	} else if n == 0 {
		return 0, ErrTokenUsed
	}
	if after != nil {
		if err := after(tx, id); err != nil {
			return 0, err
		}
	}
	// What is past the time it could answer for is dropped with the write that adds to it.
	if _, err := tx.ExecContext(ctx, `DELETE FROM exec_token WHERE created_ms < ?`, now-execTokenKeep.Milliseconds()); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// ExecTokenOf reads what a consumed token recorded, ErrNotFound when it was not consumed.
func (s *Store) ExecTokenOf(ctx context.Context, token string) (ExecToken, error) {
	var t ExecToken
	err := s.Meta.QueryRowContext(ctx, `SELECT id, cluster, actor, audit_id, state, result FROM exec_token WHERE id = ?`, token).
		Scan(&t.ID, &t.Cluster, &t.Actor, &t.AuditID, &t.State, &t.Result)
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNotFound
	}
	return t, err
}

// ExecTokenOfAudit reads the token that was consumed with the entry of the journal given, ErrNotFound when there is none.
func (s *Store) ExecTokenOfAudit(ctx context.Context, audit int64) (ExecToken, error) {
	var t ExecToken
	err := s.Meta.QueryRowContext(ctx, `SELECT id, cluster, actor, audit_id, state, result FROM exec_token WHERE audit_id = ?`, audit).
		Scan(&t.ID, &t.Cluster, &t.Actor, &t.AuditID, &t.State, &t.Result)
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNotFound
	}
	return t, err
}

// FinishExecToken records how the run of a consumed token ended.
func (s *Store) FinishExecToken(ctx context.Context, token, state, result string) error {
	_, err := s.Meta.ExecContext(ctx, `UPDATE exec_token SET state = ?, result = ? WHERE id = ?`, state, result, token)
	return err
}

// Secret gives the server secret of that name, made of random bytes at the first call and kept in the database:
// the same for every call after, a restart included.
func (s *Store) Secret(ctx context.Context, name string) ([]byte, error) {
	if v, ok := s.secrets.Load(name); ok {
		return v.([]byte), nil
	}
	fresh := make([]byte, 32)
	if _, err := rand.Read(fresh); err != nil {
		return nil, err
	}
	if _, err := s.Meta.ExecContext(ctx, `INSERT OR IGNORE INTO server_secret(name, value) VALUES (?, ?)`, name, fresh); err != nil {
		return nil, err
	}
	var kept []byte
	if err := s.Meta.QueryRowContext(ctx, `SELECT value FROM server_secret WHERE name = ?`, name).Scan(&kept); err != nil {
		return nil, err
	}
	s.secrets.Store(name, kept)
	return kept, nil
}
