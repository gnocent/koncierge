package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// MessageReading is a reading of messages that an account keeps on a topic: a name, who made it, whether whoever may read the messages
// of the topic sees it, and its address as JSON. The store keeps what it is given: the routes allow the fields of the spec and bound the
// sizes. A message is never part of it.
type MessageReading struct {
	ID      int64           `json:"id"`
	Cluster string          `json:"cluster"`
	Topic   string          `json:"topic"`
	Name    string          `json:"name"`
	Author  string          `json:"author"`
	Shared  bool            `json:"shared"`
	Spec    json.RawMessage `json:"spec"`
	Created int64           `json:"created"`
	Updated int64           `json:"updated"`
}

// MaxMessageReadings is how many readings an account keeps on a topic.
const MaxMessageReadings = 50

// ErrTooMany is returned by AddMessageReading when the author already keeps MaxMessageReadings on the topic.
var ErrTooMany = errors.New("too many")

const messageReadingColumns = `id, cluster, topic, name, author, shared, spec, created_ms, updated_ms`

func scanMessageReading(r interface{ Scan(...any) error }) (MessageReading, error) {
	var m MessageReading
	var spec string
	err := r.Scan(&m.ID, &m.Cluster, &m.Topic, &m.Name, &m.Author, &m.Shared, &spec, &m.Created, &m.Updated)
	m.Spec = json.RawMessage(spec)
	return m, err
}

// AddMessageReading keeps a reading, stamped with now, and returns it with its id; ErrExists when the author already has a reading of
// that name on the topic.
func (s *Store) AddMessageReading(ctx context.Context, m MessageReading) (MessageReading, error) {
	m.Created = s.clock.Now().UnixMilli()
	m.Updated = m.Created
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return m, err
	}
	defer tx.Rollback() // no effect after the commit
	var kept int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM message_reading WHERE cluster = ? AND topic = ? AND author = ?`, m.Cluster, m.Topic, m.Author).Scan(&kept); err != nil {
		return m, err
	}
	if kept >= MaxMessageReadings {
		return m, ErrTooMany
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO message_reading(cluster, topic, name, author, shared, spec, created_ms, updated_ms)
		VALUES (?,?,?,?,?,?,?,?) ON CONFLICT(cluster, topic, author, name) DO NOTHING`,
		m.Cluster, m.Topic, m.Name, m.Author, m.Shared, string(m.Spec), m.Created, m.Updated)
	if err != nil {
		return m, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return m, ErrExists
	}
	if m.ID, err = res.LastInsertId(); err != nil {
		return m, err
	}
	return m, tx.Commit()
}

// MessageReading reads one reading, ErrNotFound when there is none.
func (s *Store) MessageReading(ctx context.Context, id int64) (MessageReading, error) {
	m, err := scanMessageReading(s.rdb.QueryRowContext(ctx, `SELECT `+messageReadingColumns+` FROM message_reading WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrNotFound
	}
	return m, err
}

// MessageReadings lists the readings kept on a topic, all authors (the caller keeps what its reader may see), by name then author.
func (s *Store) MessageReadings(ctx context.Context, cluster, topic string) ([]MessageReading, error) {
	out := []MessageReading{}
	err := queryRows(ctx, s.rdb, `SELECT `+messageReadingColumns+` FROM message_reading WHERE cluster = ? AND topic = ? ORDER BY name, author`,
		[]any{cluster, topic}, func(r *sql.Rows) error {
			m, err := scanMessageReading(r)
			if err == nil {
				out = append(out, m)
			}
			return err
		})
	return out, err
}

// UpdateMessageReading renames a reading and sets whether it is shared, stamped with now; a non-nil spec replaces its address, nil keeps
// it (a renaming never erases what a reading holds). ErrNotFound when it is gone, ErrExists when the author has that name already.
func (s *Store) UpdateMessageReading(ctx context.Context, id int64, name string, shared bool, spec json.RawMessage) (MessageReading, error) {
	var res sql.Result
	var err error
	now := s.clock.Now().UnixMilli()
	if spec == nil {
		res, err = s.Meta.ExecContext(ctx, `UPDATE message_reading SET name = ?, shared = ?, updated_ms = ? WHERE id = ?`, name, shared, now, id)
	} else {
		res, err = s.Meta.ExecContext(ctx, `UPDATE message_reading SET name = ?, shared = ?, spec = ?, updated_ms = ? WHERE id = ?`, name, shared, string(spec), now, id)
	}
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return MessageReading{}, ErrExists
		}
		return MessageReading{}, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return MessageReading{}, errors.Join(err, ErrNotFound)
	}
	return s.MessageReading(ctx, id)
}

// DeleteMessageReading removes a reading, ErrNotFound when it is gone.
func (s *Store) DeleteMessageReading(ctx context.Context, id int64) error {
	res, err := s.Meta.ExecContext(ctx, `DELETE FROM message_reading WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrNotFound)
	}
	return nil
}
