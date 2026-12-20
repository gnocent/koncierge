package store

import (
	"context"
	"database/sql"
	"errors"
)

// Session is a web session (the token itself is never stored, only its hash).
type Session struct {
	TokenHash  string
	User       string
	CSRF       string
	CreatedMs  int64
	LastSeenMs int64
	ExpiresMs  int64 // absolute end
	// Origin is the JSON of the groups that gave the roles of an OIDC sign-in (names of groups, never a token); empty for the others.
	Origin string
}

// CreateSession stores a session.
func (s *Store) CreateSession(ctx context.Context, se Session) error {
	_, err := s.Meta.ExecContext(ctx, `INSERT INTO session(token_hash, user_name, csrf, created_ms, last_seen_ms, expires_ms, role_origin) VALUES (?,?,?,?,?,?,?)`,
		se.TokenHash, se.User, se.CSRF, se.CreatedMs, se.LastSeenMs, se.ExpiresMs, se.Origin)
	return err
}

// SessionByHash returns a session (expired ones included).
func (s *Store) SessionByHash(ctx context.Context, hash string) (Session, error) {
	se := Session{TokenHash: hash}
	err := s.rdb.QueryRowContext(ctx, `SELECT user_name, csrf, created_ms, last_seen_ms, expires_ms, role_origin FROM session WHERE token_hash = ?`, hash).
		Scan(&se.User, &se.CSRF, &se.CreatedMs, &se.LastSeenMs, &se.ExpiresMs, &se.Origin)
	if errors.Is(err, sql.ErrNoRows) {
		return se, ErrNotFound
	}
	return se, err
}

// TouchSession records an activity of the session.
func (s *Store) TouchSession(ctx context.Context, hash string, lastSeenMs int64) error {
	_, err := s.Meta.ExecContext(ctx, `UPDATE session SET last_seen_ms = ? WHERE token_hash = ?`, lastSeenMs, hash)
	return err
}

// DeleteSession removes a session (logout).
func (s *Store) DeleteSession(ctx context.Context, hash string) error {
	_, err := s.Meta.ExecContext(ctx, `DELETE FROM session WHERE token_hash = ?`, hash)
	return err
}

// DeleteUserSessions removes the sessions of an account, except the one
// whose hash is keep ("" for none): after a password or role change.
func (s *Store) DeleteUserSessions(ctx context.Context, name, keep string) error {
	_, err := s.Meta.ExecContext(ctx, `DELETE FROM session WHERE user_name = ? AND token_hash <> ?`, name, keep)
	return err
}

// DeleteExpiredSessions removes the sessions past their absolute end or
// unused for longer than idleMs at nowMs, and returns how many went.
func (s *Store) DeleteExpiredSessions(ctx context.Context, nowMs, idleMs int64) (int64, error) {
	res, err := s.Meta.ExecContext(ctx, `DELETE FROM session WHERE expires_ms <= ? OR last_seen_ms < ?`, nowMs, nowMs-idleMs)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
