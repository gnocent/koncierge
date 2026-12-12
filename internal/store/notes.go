package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// Note is a note of the organisation: a title, keywords and a text in Markdown,
// kept as written, about one cluster, or one team, or neither (a general note).
// The bounds are those of the routes; the store keeps what it is given.
type Note struct {
	ID       int64    `json:"id"`
	Title    string   `json:"title"`
	Keywords []string `json:"keywords"`
	Body     string   `json:"body"`
	// Cluster and Team say what the note is about; at most one is set.
	Cluster string `json:"cluster,omitempty"`
	Team    string `json:"team,omitempty"`
	// Author saved it last; Created and Updated are Unix ms.
	Author  string `json:"author"`
	Created int64  `json:"created"`
	Updated int64  `json:"updated"`
}

// NoteFilter narrows Notes: a note must satisfy every field that is set.
type NoteFilter struct {
	Cluster string // about this cluster
	Team    string // about this team
	General bool   // about neither
}

// Matches says whether the words of q (separated by blanks, in any case) all
// appear in the title, the keywords or the text of the note. An empty q matches.
func (n Note) Matches(q string) bool {
	words := strings.Fields(strings.ToLower(q))
	if len(words) == 0 {
		return true
	}
	hay := strings.ToLower(n.Title + "\n" + strings.Join(n.Keywords, "\n") + "\n" + n.Body)
	for _, w := range words {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

const noteColumns = `id, title, keywords, body, cluster, team, author, created_ms, updated_ms`

func scanNote(r interface{ Scan(...any) error }) (Note, error) {
	var n Note
	var keywords string
	if err := r.Scan(&n.ID, &n.Title, &keywords, &n.Body, &n.Cluster, &n.Team, &n.Author, &n.Created, &n.Updated); err != nil {
		return n, err
	}
	if err := json.Unmarshal([]byte(keywords), &n.Keywords); err != nil {
		return n, err
	}
	if n.Keywords == nil {
		n.Keywords = []string{}
	}
	return n, nil
}

// Note reads a note, ErrNotFound when there is none.
func (s *Store) Note(ctx context.Context, id int64) (Note, error) {
	n, err := scanNote(s.rdb.QueryRowContext(ctx, `SELECT `+noteColumns+` FROM org_note WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return n, ErrNotFound
	}
	return n, err
}

// Notes lists the notes that satisfy the filter, the latest saved first.
func (s *Store) Notes(ctx context.Context, f NoteFilter) ([]Note, error) {
	q, args := `SELECT `+noteColumns+` FROM org_note WHERE 1=1`, []any{}
	if f.General {
		q += ` AND cluster = '' AND team = ''`
	}
	if f.Cluster != "" {
		q += ` AND cluster = ?`
		args = append(args, f.Cluster)
	}
	if f.Team != "" {
		q += ` AND team = ?`
		args = append(args, f.Team)
	}
	out := []Note{}
	err := queryRows(ctx, s.rdb, q+` ORDER BY updated_ms DESC, id DESC`, args, func(r *sql.Rows) error {
		n, err := scanNote(r)
		if err == nil {
			out = append(out, n)
		}
		return err
	})
	return out, err
}

// AddNote saves a new note, stamped with now, and returns it with its id.
func (s *Store) AddNote(ctx context.Context, n Note) (Note, error) {
	keywords, err := noteKeywords(n)
	if err != nil {
		return n, err
	}
	n.Created = s.clock.Now().UnixMilli()
	n.Updated = n.Created
	res, err := s.Meta.ExecContext(ctx, `INSERT INTO org_note(title, keywords, body, cluster, team, author, created_ms, updated_ms) VALUES (?,?,?,?,?,?,?,?)`,
		n.Title, keywords, n.Body, n.Cluster, n.Team, n.Author, n.Created, n.Updated)
	if err != nil {
		return n, err
	}
	n.ID, err = res.LastInsertId()
	return n, err
}

// UpdateNote replaces what a note says and what it is about (not its creation
// date), stamped with now; ErrNotFound when it is gone. The note saved is returned.
func (s *Store) UpdateNote(ctx context.Context, n Note) (Note, error) {
	keywords, err := noteKeywords(n)
	if err != nil {
		return n, err
	}
	n.Updated = s.clock.Now().UnixMilli()
	res, err := s.Meta.ExecContext(ctx, `UPDATE org_note SET title = ?, keywords = ?, body = ?, cluster = ?, team = ?, author = ?, updated_ms = ? WHERE id = ?`,
		n.Title, keywords, n.Body, n.Cluster, n.Team, n.Author, n.Updated, n.ID)
	if err != nil {
		return n, err
	}
	if c, err := res.RowsAffected(); err != nil || c == 0 {
		return n, errors.Join(err, ErrNotFound)
	}
	return s.Note(ctx, n.ID)
}

// DeleteNote removes a note, ErrNotFound when it is gone.
func (s *Store) DeleteNote(ctx context.Context, id int64) error {
	res, err := s.Meta.ExecContext(ctx, `DELETE FROM org_note WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if c, err := res.RowsAffected(); err != nil || c == 0 {
		return errors.Join(err, ErrNotFound)
	}
	return nil
}

func noteKeywords(n Note) (string, error) {
	if n.Keywords == nil {
		return "[]", nil
	}
	b, err := json.Marshal(n.Keywords)
	return string(b), err
}
