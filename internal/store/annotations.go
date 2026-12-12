package store

import (
	"context"
	"database/sql"
	"errors"
)

// ErrConflict says that what a person meant to change was changed by somebody else since they read it.
var ErrConflict = errors.New("changed meanwhile")

// The natures and the scopes of an annotation.
const (
	AnnotationNote   = "note"   // a remark
	AnnotationChange = "change" // a change that Koncierge did not see: made by hand or by another tool
)

// Annotation is what a person knows about a cluster and Koncierge cannot see. It is always about a cluster; Scope and Name say what
// it is about there (Name is empty for the cluster itself). To is 0 for an instant. Times are Unix ms. The bounds (500
// characters of text, 64 of reference) are those of the routes.
type Annotation struct {
	ID      int64  `json:"id"`
	Cluster string `json:"cluster"`
	Nature  string `json:"nature"`
	Scope   string `json:"scope"`
	Name    string `json:"name,omitempty"`
	From    int64  `json:"from"`
	To      int64  `json:"to,omitempty"`
	Text    string `json:"text"`
	Ref     string `json:"ref,omitempty"`
	Author  string `json:"author"`
	Created int64  `json:"created"`
	Updated int64  `json:"updated"`
}

const annotationColumns = `id, cluster, nature, scope, name, from_ms, to_ms, text, ref, author, created_ms, updated_ms`

func scanAnnotation(r interface{ Scan(...any) error }) (Annotation, error) {
	var a Annotation
	err := r.Scan(&a.ID, &a.Cluster, &a.Nature, &a.Scope, &a.Name, &a.From, &a.To, &a.Text, &a.Ref, &a.Author, &a.Created, &a.Updated)
	return a, err
}

// Annotation reads one, ErrNotFound when there is none.
func (s *Store) Annotation(ctx context.Context, id int64) (Annotation, error) {
	a, err := scanAnnotation(s.rdb.QueryRowContext(ctx, `SELECT `+annotationColumns+` FROM annotation WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	return a, err
}

// Annotations lists those of a cluster that touch [from, to] (to <= 0: no upper bound), the oldest first. An annotation
// touches the window when it starts before its end and ends (or happens) after its start.
func (s *Store) Annotations(ctx context.Context, cluster string, from, to int64) ([]Annotation, error) {
	q, args := `SELECT `+annotationColumns+` FROM annotation WHERE cluster = ? AND max(from_ms, to_ms) >= ?`, []any{cluster, from}
	if to > 0 {
		q += ` AND from_ms <= ?`
		args = append(args, to)
	}
	out := []Annotation{}
	err := queryRows(ctx, s.rdb, q+` ORDER BY from_ms, id`, args, func(r *sql.Rows) error {
		a, err := scanAnnotation(r)
		if err == nil {
			out = append(out, a)
		}
		return err
	})
	return out, err
}

// AddAnnotation saves a new annotation, stamped with now, and returns it with its id.
func (s *Store) AddAnnotation(ctx context.Context, a Annotation) (Annotation, error) {
	a.Created = s.clock.Now().UnixMilli()
	a.Updated = a.Created
	res, err := s.Meta.ExecContext(ctx, `INSERT INTO annotation(cluster, nature, scope, name, from_ms, to_ms, text, ref, author, created_ms, updated_ms) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		a.Cluster, a.Nature, a.Scope, a.Name, a.From, a.To, a.Text, a.Ref, a.Author, a.Created, a.Updated)
	if err != nil {
		return a, err
	}
	a.ID, err = res.LastInsertId()
	return a, err
}

// UpdateAnnotation replaces what an annotation says, when it is still as the caller read it (a.Updated is the stamp read):
// ErrConflict when somebody saved it since, ErrNotFound when it is gone. The cluster and the creation date stay. The
// annotation saved is returned.
func (s *Store) UpdateAnnotation(ctx context.Context, a Annotation) (Annotation, error) {
	read := a.Updated
	now := max(s.clock.Now().UnixMilli(), read+1) // two saves in one millisecond are still two stamps
	res, err := s.Meta.ExecContext(ctx, `UPDATE annotation SET nature = ?, scope = ?, name = ?, from_ms = ?, to_ms = ?, text = ?, ref = ?, author = ?, updated_ms = ?
		WHERE id = ? AND updated_ms = ?`, a.Nature, a.Scope, a.Name, a.From, a.To, a.Text, a.Ref, a.Author, now, a.ID, read)
	if err != nil {
		return a, err
	}
	if c, err := res.RowsAffected(); err != nil || c == 0 {
		if err != nil {
			return a, err
		}
		if _, err := s.Annotation(ctx, a.ID); err != nil {
			return a, err
		}
		return a, ErrConflict
	}
	return s.Annotation(ctx, a.ID)
}

// DeleteAnnotation removes one for good, ErrNotFound when it is gone.
func (s *Store) DeleteAnnotation(ctx context.Context, id int64) error {
	res, err := s.Meta.ExecContext(ctx, `DELETE FROM annotation WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if c, err := res.RowsAffected(); err != nil || c == 0 {
		return errors.Join(err, ErrNotFound)
	}
	return nil
}
