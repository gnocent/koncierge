package store

import (
	"context"
	"database/sql"
	"errors"
)

// User is a web account. Password holds an argon2id hash for local
// accounts; LDAP users are recorded at their first login, without password.
type User struct {
	Name        string
	Role        string // reader, operator, none: the role on the clusters without a role of their own
	Source      string // local, ldap
	Password    string
	CreatedMs   int64
	LastLoginMs int64  // 0: never
	Prefs       string // JSON (lang, theme), "" when unset
	// Unmasked is what the groups of a directory account said, at its last
	// check, of its right to read the masked fields in the clear. The accounts
	// named in the configuration are not marked here.
	Unmasked bool
	// Subject binds an account of the identity provider to the person it was made for: the issuer and the
	// sub of the ID token, joined by a space. Empty for the other sources. SaveUser keeps it when empty.
	Subject string
	// Clusters, when not nil, replaces the roles of the account on the
	// clusters that have their own (cluster to reader, operator or none) as
	// CreateUser and SaveUser write it. The readings leave it empty: see
	// UserClusterRoles.
	Clusters map[string]string
}

const userCols = `name, role, source, coalesce(password, ''), created_ms, coalesce(last_login_ms, 0), coalesce(prefs, ''), unmasked, coalesce((SELECT subject FROM user_oidc WHERE user_oidc.name = user.name), '')`

func scanUser(r interface{ Scan(...any) error }) (User, error) {
	var u User
	err := r.Scan(&u.Name, &u.Role, &u.Source, &u.Password, &u.CreatedMs, &u.LastLoginMs, &u.Prefs, &u.Unmasked, &u.Subject)
	return u, err
}

// Users lists the accounts by name.
func (s *Store) Users(ctx context.Context) ([]User, error) {
	rows, err := s.rdb.QueryContext(ctx, `SELECT `+userCols+` FROM user ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// User returns one account.
func (s *Store) User(ctx context.Context, name string) (User, error) {
	u, err := scanUser(s.rdb.QueryRowContext(ctx, `SELECT `+userCols+` FROM user WHERE name = ?`, name))
	if errors.Is(err, sql.ErrNoRows) {
		return u, ErrNotFound
	}
	return u, err
}

// UserClusterRoles returns the roles of an account on the clusters that have
// their own: cluster to reader, operator or none.
func (s *Store) UserClusterRoles(ctx context.Context, name string) (map[string]string, error) {
	out := map[string]string{}
	err := queryRows(ctx, s.rdb, `SELECT cluster, role FROM user_cluster_role WHERE name = ?`, []any{name}, func(r *sql.Rows) error {
		var cluster, role string
		if err := r.Scan(&cluster, &role); err != nil {
			return err
		}
		out[cluster] = role
		return nil
	})
	return out, err
}

// putClusterRoles replaces the roles of an account on its clusters.
func putClusterRoles(ctx context.Context, tx *sql.Tx, name string, roles map[string]string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_cluster_role WHERE name = ?`, name); err != nil {
		return err
	}
	for cluster, role := range roles {
		if _, err := tx.ExecContext(ctx, `INSERT INTO user_cluster_role(name, cluster, role) VALUES (?,?,?)`, name, cluster, role); err != nil {
			return err
		}
	}
	return nil
}

// CreateUser adds an account; ErrExists when the name is taken.
func (s *Store) CreateUser(ctx context.Context, u User) error {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // no effect after the commit
	res, err := tx.ExecContext(ctx, `INSERT INTO user(name, role, source, password, created_ms) VALUES (?,?,?,?,?)
		ON CONFLICT(name) DO NOTHING`, u.Name, u.Role, u.Source, nullStr(u.Password), s.clock.Now().UnixMilli())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrExists
	}
	if u.Clusters != nil {
		if err := putClusterRoles(ctx, tx, u.Name, u.Clusters); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ErrSubjectBound: the account is already bound to another subject of an identity provider; nothing was written.
var ErrSubjectBound = errors.New("the account is bound to another subject")

// SaveUser creates or updates an account: role, source and Unmasked are replaced,
// the password is kept when empty (directory accounts at each login), the
// roles on the clusters are replaced when u.Clusters is not nil.
func (s *Store) SaveUser(ctx context.Context, u User) error {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // no effect after the commit
	if _, err := tx.ExecContext(ctx, `INSERT INTO user(name, role, source, password, created_ms, unmasked) VALUES (?,?,?,?,?,?)
		ON CONFLICT(name) DO UPDATE SET role = excluded.role, source = excluded.source,
		password = coalesce(excluded.password, user.password), unmasked = excluded.unmasked`,
		u.Name, u.Role, u.Source, nullStr(u.Password), s.clock.Now().UnixMilli(), u.Unmasked); err != nil {
		return err
	}
	if u.Subject != "" {
		// The binding of a name to a subject is written once; another subject already there refuses the whole save.
		var bound string
		if _, err := tx.ExecContext(ctx, `INSERT INTO user_oidc(name, subject) VALUES (?,?)
			ON CONFLICT(name) DO NOTHING`, u.Name, u.Subject); err != nil {
			// The subject unique index refuses a subject already bound under another name (a concurrent sign-in):
			// that is a refusal, not a failure of the store.
			var other string
			if tx.QueryRowContext(ctx, `SELECT name FROM user_oidc WHERE subject = ? AND name <> ?`, u.Subject, u.Name).Scan(&other) == nil {
				return ErrSubjectBound
			}
			return err
		}
		if err := tx.QueryRowContext(ctx, `SELECT subject FROM user_oidc WHERE name = ?`, u.Name).Scan(&bound); err != nil {
			return err
		}
		if bound != u.Subject {
			return ErrSubjectBound
		}
	}
	if u.Clusters != nil {
		if err := putClusterRoles(ctx, tx, u.Name, u.Clusters); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// UpdateUserRoles sets the role of an account and replaces its roles on the
// clusters, together; ErrNotFound when it has no such account.
func (s *Store) UpdateUserRoles(ctx context.Context, name, role string, clusters map[string]string) error {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // no effect after the commit
	res, err := tx.ExecContext(ctx, `UPDATE user SET role = ? WHERE name = ?`, role, name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if err := putClusterRoles(ctx, tx, name, clusters); err != nil {
		return err
	}
	return tx.Commit()
}

// SetPassword replaces the password hash of an account.
func (s *Store) SetPassword(ctx context.Context, name, hash string) error {
	res, err := s.Meta.ExecContext(ctx, `UPDATE user SET password = ? WHERE name = ?`, hash, name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ChangePassword replaces the password hash of an account and, in the same
// transaction, ends its sessions but keep (the one that asks) and revokes its
// tokens: whoever knew the old password is out, or nothing changed.
// ErrNotFound when it has no such account.
func (s *Store) ChangePassword(ctx context.Context, name, hash, keep string) error {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // no effect after the commit
	res, err := tx.ExecContext(ctx, `UPDATE user SET password = ? WHERE name = ?`, hash, name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM session WHERE user_name = ? AND token_hash <> ?`, name, keep); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM api_token WHERE user_name = ?`, name); err != nil {
		return err
	}
	return tx.Commit()
}

// SetLastLogin records a login of the account.
func (s *Store) SetLastLogin(ctx context.Context, name string) error {
	_, err := s.Meta.ExecContext(ctx, `UPDATE user SET last_login_ms = ? WHERE name = ?`, s.clock.Now().UnixMilli(), name)
	return err
}

// SetUserPrefs stores the UI preferences (JSON) of an account.
func (s *Store) SetUserPrefs(ctx context.Context, name, prefs string) error {
	res, err := s.Meta.ExecContext(ctx, `UPDATE user SET prefs = ? WHERE name = ?`, nullStr(prefs), name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateUserPrefs reads the stored preferences of an account and writes what change makes of them, in one transaction (the
// writer is a single connection): two updates that cross do not lose each other's. A change that fails writes nothing.
func (s *Store) UpdateUserPrefs(ctx context.Context, name string, change func(stored string) (string, error)) error {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var stored sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT prefs FROM user WHERE name = ?`, name).Scan(&stored); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	next, err := change(stored.String)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE user SET prefs = ? WHERE name = ?`, nullStr(next), name); err != nil {
		return err
	}
	return tx.Commit()
}
