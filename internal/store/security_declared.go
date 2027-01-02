package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

// SecurityDeclared is what a super administrator says of the security of a cluster that the brokers do not tell: the
// principals of super.users and the default allow.everyone.if.no.acl.found (nil: not said). It is kept apart
// from what is read, and nothing of it is written to Kafka.
//
// A declaration has one author and one date, not one per setting: the screen saves both settings as one block, and whoever saves it
// stands behind what they saw there (left so on purpose).
type SecurityDeclared struct {
	Cluster       string
	SuperUsers    []string
	AllowEveryone *bool
	Author        string
	Updated       int64 // Unix ms
}

// SecurityDeclared reads the declaration of a cluster, ErrNotFound when it has none.
func (s *Store) SecurityDeclared(ctx context.Context, cluster string) (SecurityDeclared, error) {
	return securityDeclared(ctx, s.rdb, cluster)
}

func securityDeclared(ctx context.Context, q rowQuerier, cluster string) (SecurityDeclared, error) {
	d := SecurityDeclared{Cluster: cluster}
	var users string
	var allow sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT super_users, allow_everyone, author, updated_ms FROM security_declared WHERE cluster = ?`, cluster).
		Scan(&users, &allow, &d.Author, &d.Updated)
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrNotFound
	}
	if err != nil {
		return d, err
	}
	if err := json.Unmarshal([]byte(users), &d.SuperUsers); err != nil {
		return d, err
	}
	if allow.Valid {
		b := allow.Int64 != 0
		d.AllowEveryone = &b
	}
	return d, nil
}

// SetSecurityDeclared replaces the whole declaration of a cluster (stamped with now), or removes it when both parts are
// empty. It gives the one that it found and says whether anything changed: the same state keeps its author and its date.
// The reading, the merge and the writing are one transaction: merge is given what was found (the zero value when nothing) and
// gives the state to write, so that of two people who declare at once, the second builds on what the first wrote. It gives the state
// found, and the one written (without author and date), for the journal.
func (s *Store) SetSecurityDeclared(ctx context.Context, cluster, author string, merge func(found SecurityDeclared) ([]string, *bool, error)) (before, after SecurityDeclared, changed bool, err error) {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return before, after, false, err
	}
	defer tx.Rollback() // no effect after the commit
	before, err = securityDeclared(ctx, tx, cluster)
	had := err == nil
	if err != nil && !errors.Is(err, ErrNotFound) {
		return before, after, false, err
	}
	superUsers, allowEveryone, err := merge(before)
	if err != nil {
		return before, after, false, err
	}
	after = SecurityDeclared{SuperUsers: superUsers, AllowEveryone: allowEveryone}
	if len(superUsers) == 0 && allowEveryone == nil {
		if !had {
			return before, after, false, nil
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM security_declared WHERE cluster = ?`, cluster); err != nil {
			return before, after, false, err
		}
		err = tx.Commit()
		return before, after, err == nil, err
	}
	if had && slices.Equal(before.SuperUsers, superUsers) && (before.AllowEveryone == nil) == (allowEveryone == nil) &&
		(allowEveryone == nil || *before.AllowEveryone == *allowEveryone) {
		return before, after, false, nil
	}
	if superUsers == nil {
		superUsers = []string{}
	}
	users, err := json.Marshal(superUsers)
	if err != nil {
		return before, after, false, err
	}
	var allow any
	if allowEveryone != nil {
		allow = 0
		if *allowEveryone {
			allow = 1
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO security_declared(cluster, super_users, allow_everyone, author, updated_ms) VALUES (?,?,?,?,?)
		ON CONFLICT (cluster) DO UPDATE SET super_users = excluded.super_users, allow_everyone = excluded.allow_everyone, author = excluded.author, updated_ms = excluded.updated_ms`,
		cluster, string(users), allow, author, s.clock.Now().UnixMilli()); err != nil {
		return before, after, false, err
	}
	err = tx.Commit()
	return before, after, err == nil, err
}
