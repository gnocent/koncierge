package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// CatalogEntry is what is said of a topic in Koncierge: a description and tags.
type CatalogEntry struct {
	Cluster     string   `json:"cluster"`
	Topic       string   `json:"topic"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	// Author saved it last, at Updated (Unix ms).
	Author  string `json:"author"`
	Updated int64  `json:"updated"`
}

// Empty says that an entry holds nothing: saving it removes the entry.
func (e CatalogEntry) Empty() bool { return e.Description == "" && len(e.Tags) == 0 }

const catalogColumns = `cluster, topic, description, tags, author, updated_ms`

func scanCatalog(r interface{ Scan(...any) error }) (CatalogEntry, error) {
	var e CatalogEntry
	var tags string
	if err := r.Scan(&e.Cluster, &e.Topic, &e.Description, &tags, &e.Author, &e.Updated); err != nil {
		return e, err
	}
	if err := json.Unmarshal([]byte(tags), &e.Tags); err != nil {
		return e, err
	}
	if e.Tags == nil {
		e.Tags = []string{}
	}
	return e, nil
}

// CatalogEntry reads the entry of a topic, ErrNotFound when it has none.
func (s *Store) CatalogEntry(ctx context.Context, cluster, topic string) (CatalogEntry, error) {
	e, err := scanCatalog(s.rdb.QueryRowContext(ctx, `SELECT `+catalogColumns+` FROM topic_catalog WHERE cluster = ? AND topic = ?`, cluster, topic))
	if errors.Is(err, sql.ErrNoRows) {
		return e, ErrNotFound
	}
	return e, err
}

// CatalogEntries lists the entries of a cluster by topic name.
func (s *Store) CatalogEntries(ctx context.Context, cluster string) ([]CatalogEntry, error) {
	out := []CatalogEntry{}
	err := queryRows(ctx, s.rdb, `SELECT `+catalogColumns+` FROM topic_catalog WHERE cluster = ? ORDER BY topic`, []any{cluster}, func(r *sql.Rows) error {
		e, err := scanCatalog(r)
		if err == nil {
			out = append(out, e)
		}
		return err
	})
	return out, err
}

// PutCatalogEntry saves the entry of a topic, which is stamped with now; an
// empty entry removes it. The entry saved is returned, without author and date
// when it was removed.
func (s *Store) PutCatalogEntry(ctx context.Context, e CatalogEntry) (CatalogEntry, error) {
	if e.Empty() {
		_, err := s.Meta.ExecContext(ctx, `DELETE FROM topic_catalog WHERE cluster = ? AND topic = ?`, e.Cluster, e.Topic)
		return CatalogEntry{Cluster: e.Cluster, Topic: e.Topic, Tags: []string{}}, err
	}
	if e.Tags == nil {
		e.Tags = []string{}
	}
	tags, err := json.Marshal(e.Tags)
	if err != nil {
		return e, err
	}
	e.Updated = s.clock.Now().UnixMilli()
	_, err = s.Meta.ExecContext(ctx, `INSERT INTO topic_catalog(`+catalogColumns+`) VALUES (?,?,?,?,?,?)
		ON CONFLICT (cluster, topic) DO UPDATE SET description = excluded.description, tags = excluded.tags,
		author = excluded.author, updated_ms = excluded.updated_ms`,
		e.Cluster, e.Topic, e.Description, string(tags), e.Author, e.Updated)
	return e, err
}
