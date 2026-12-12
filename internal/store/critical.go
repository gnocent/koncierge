package store

import (
	"context"
	"database/sql"
	"errors"
)

// The kinds of object that carry the mark "critical".
const (
	CriticalTopic = "topic"
	CriticalGroup = "group"
)

// CriticalMark is the mark "critical" of a topic or a group: it exists or it does not, and says who put
// it and when (Unix ms).
type CriticalMark struct {
	Cluster string `json:"cluster"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Author  string `json:"author"`
	Updated int64  `json:"updated"`
}

// CriticalMarks lists the marks of a cluster, of one kind or (kind empty) of both, ordered by kind and
// name: one query, for the lists.
func (s *Store) CriticalMarks(ctx context.Context, cluster, kind string) ([]CriticalMark, error) {
	out := []CriticalMark{}
	q, args := `SELECT cluster, kind, name, author, updated_ms FROM critical_mark WHERE cluster = ?`, []any{cluster}
	if kind != "" {
		q, args = q+` AND kind = ?`, append(args, kind)
	}
	err := queryRows(ctx, s.rdb, q+` ORDER BY kind, name`, args, func(r *sql.Rows) error {
		var m CriticalMark
		if err := r.Scan(&m.Cluster, &m.Kind, &m.Name, &m.Author, &m.Updated); err != nil {
			return err
		}
		out = append(out, m)
		return nil
	})
	return out, err
}

// CriticalMark reads the mark of an object, ErrNotFound when it has none.
func (s *Store) CriticalMark(ctx context.Context, cluster, kind, name string) (CriticalMark, error) {
	var m CriticalMark
	err := s.rdb.QueryRowContext(ctx, `SELECT cluster, kind, name, author, updated_ms FROM critical_mark WHERE cluster = ? AND kind = ? AND name = ?`,
		cluster, kind, name).Scan(&m.Cluster, &m.Kind, &m.Name, &m.Author, &m.Updated)
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrNotFound
	}
	return m, err
}

// SetCritical puts the mark on an object (stamped with now) or removes it, and says whether anything
// changed: a mark that is already there keeps its author and its date.
func (s *Store) SetCritical(ctx context.Context, cluster, kind, name, author string, on bool) (bool, error) {
	var res sql.Result
	var err error
	if on {
		res, err = s.Meta.ExecContext(ctx, `INSERT INTO critical_mark(cluster, kind, name, author, updated_ms) VALUES (?,?,?,?,?)
			ON CONFLICT (cluster, kind, name) DO NOTHING`, cluster, kind, name, author, s.clock.Now().UnixMilli())
	} else {
		res, err = s.Meta.ExecContext(ctx, `DELETE FROM critical_mark WHERE cluster = ? AND kind = ? AND name = ?`, cluster, kind, name)
	}
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
