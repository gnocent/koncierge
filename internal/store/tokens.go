package store

import (
	"context"
	"database/sql"
	"errors"
)

// Token is a personal token of an account, which an assistant presents to
// the MCP server (the token itself is never stored, only its hash).
type Token struct {
	ID         int64  `json:"id"`
	Hash       string `json:"-"`
	User       string `json:"-"`
	Name       string `json:"name"`
	CreatedMs  int64  `json:"created_ms"`
	LastUsedMs int64  `json:"last_used_ms"` // 0: never
	ExpiresMs  int64  `json:"expires_ms"`
}

// MaxTokens bounds the tokens of one account.
const MaxTokens = 20

// CreateToken stores a token and returns its id.
func (s *Store) CreateToken(ctx context.Context, t Token) (int64, error) {
	res, err := s.Meta.ExecContext(ctx, `INSERT INTO api_token(token_hash, user_name, name, created_ms, expires_ms) VALUES (?,?,?,?,?)`,
		t.Hash, t.User, t.Name, t.CreatedMs, t.ExpiresMs)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// TokenByHash returns a token (expired ones included).
func (s *Store) TokenByHash(ctx context.Context, hash string) (Token, error) {
	t := Token{Hash: hash}
	err := s.rdb.QueryRowContext(ctx, `SELECT id, user_name, name, created_ms, last_used_ms, expires_ms FROM api_token WHERE token_hash = ?`, hash).
		Scan(&t.ID, &t.User, &t.Name, &t.CreatedMs, &t.LastUsedMs, &t.ExpiresMs)
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNotFound
	}
	return t, err
}

// Tokens lists the tokens of an account, newest first.
func (s *Store) Tokens(ctx context.Context, user string) ([]Token, error) {
	rows, err := s.rdb.QueryContext(ctx, `SELECT id, name, created_ms, last_used_ms, expires_ms FROM api_token WHERE user_name = ? ORDER BY id DESC`, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Token{}
	for rows.Next() {
		t := Token{User: user}
		if err := rows.Scan(&t.ID, &t.Name, &t.CreatedMs, &t.LastUsedMs, &t.ExpiresMs); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// TouchToken records a use of the token.
func (s *Store) TouchToken(ctx context.Context, hash string, lastUsedMs int64) error {
	_, err := s.Meta.ExecContext(ctx, `UPDATE api_token SET last_used_ms = ? WHERE token_hash = ?`, lastUsedMs, hash)
	return err
}

// DeleteUserTokens revokes every token of an account: after a change of its
// password, whoever knew the old one may have made some.
func (s *Store) DeleteUserTokens(ctx context.Context, user string) error {
	_, err := s.Meta.ExecContext(ctx, `DELETE FROM api_token WHERE user_name = ?`, user)
	return err
}

// DeleteToken revokes a token of an account; ErrNotFound when it has no
// such token.
func (s *Store) DeleteToken(ctx context.Context, user string, id int64) error {
	res, err := s.Meta.ExecContext(ctx, `DELETE FROM api_token WHERE user_name = ? AND id = ?`, user, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteExpiredTokens removes the tokens past their end at nowMs, and
// returns how many went.
func (s *Store) DeleteExpiredTokens(ctx context.Context, nowMs int64) (int64, error) {
	res, err := s.Meta.ExecContext(ctx, `DELETE FROM api_token WHERE expires_ms <= ?`, nowMs)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
