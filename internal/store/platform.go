package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// PlatformAccess is a platform access: the secret that a shared agent presents to the MCP
// server, to ask on behalf of a person. Only the hash of the secret is stored.
type PlatformAccess struct {
	ID   int64  `json:"id"`
	Hash string `json:"-"`
	Name string `json:"name"`
	// Groups are the directory groups (DNs) the access may represent: a person who is in none of
	// them is refused.
	Groups []string `json:"groups"`
	// AllowedIPs are the addresses and CIDR prefixes (IPv4 and IPv6, in their canonical spelling)
	// that the secret may be presented from; never empty.
	AllowedIPs []string `json:"allowed_ips"`
	CreatedMs  int64    `json:"created_ms"`
	CreatedBy  string   `json:"created_by"`
	LastUsedMs int64    `json:"last_used_ms"` // 0: never
}

// CreatePlatformAccess stores an access and returns its id; ErrExists when the name is taken.
func (s *Store) CreatePlatformAccess(ctx context.Context, a PlatformAccess) (int64, error) {
	groups, err := json.Marshal(a.Groups)
	if err != nil {
		return 0, err
	}
	ips, err := json.Marshal(a.AllowedIPs)
	if err != nil {
		return 0, err
	}
	res, err := s.Meta.ExecContext(ctx, `INSERT INTO platform_access(secret_hash, name, groups, allowed_ips, created_ms, created_by) VALUES (?,?,?,?,?,?)`,
		a.Hash, a.Name, string(groups), string(ips), a.CreatedMs, a.CreatedBy)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return 0, ErrExists
		}
		return 0, err
	}
	return res.LastInsertId()
}

const platformColumns = `id, name, groups, allowed_ips, created_ms, created_by, last_used_ms`

func scanPlatform(r interface{ Scan(...any) error }, a *PlatformAccess) error {
	var groups, ips string
	if err := r.Scan(&a.ID, &a.Name, &groups, &ips, &a.CreatedMs, &a.CreatedBy, &a.LastUsedMs); err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(groups), &a.Groups); err != nil {
		return err
	}
	return json.Unmarshal([]byte(ips), &a.AllowedIPs)
}

// PlatformAccessByHash returns the access whose secret has this hash, ErrNotFound when there is none (or it was revoked).
func (s *Store) PlatformAccessByHash(ctx context.Context, hash string) (PlatformAccess, error) {
	a := PlatformAccess{Hash: hash}
	err := scanPlatform(s.rdb.QueryRowContext(ctx, `SELECT `+platformColumns+` FROM platform_access WHERE secret_hash = ?`, hash), &a)
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	return a, err
}

// PlatformAccesses lists the accesses, newest first (without their hash).
func (s *Store) PlatformAccesses(ctx context.Context) ([]PlatformAccess, error) {
	rows, err := s.rdb.QueryContext(ctx, `SELECT `+platformColumns+` FROM platform_access ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PlatformAccess{}
	for rows.Next() {
		var a PlatformAccess
		if err := scanPlatform(rows, &a); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// TouchPlatformAccess records a use of the access.
func (s *Store) TouchPlatformAccess(ctx context.Context, hash string, lastUsedMs int64) error {
	_, err := s.Meta.ExecContext(ctx, `UPDATE platform_access SET last_used_ms = ? WHERE secret_hash = ?`, lastUsedMs, hash)
	return err
}

// DeletePlatformAccess revokes an access; ErrNotFound when it is gone.
func (s *Store) DeletePlatformAccess(ctx context.Context, id int64) error {
	res, err := s.Meta.ExecContext(ctx, `DELETE FROM platform_access WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
