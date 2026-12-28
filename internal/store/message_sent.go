package store

import (
	"context"
	"database/sql"
	"errors"
	"math"
)

// MessageSent is a line of the log of sent messages: what was sent, by whom, to whom and how it ended. Text is the exact text, Pieces
// the list of the photos (titles, objects, dates), Channels, Recipients, Clusters and About are JSON. No image is kept. Audit is the
// id of the audit entry written before the network.
type MessageSent struct {
	ID         int64  `json:"id"`
	Draft      int64  `json:"-"` // the draft it was made from, set when the send begins: the draft reads from it that it is sent
	Author     string `json:"author"`
	State      string `json:"state"` // sending, sent, failed, unknown
	Reason     string `json:"reason"`
	Detail     string `json:"detail"`
	At         int64  `json:"at"`
	Subject    string `json:"subject"`
	Text       string `json:"text"`
	Pieces     string `json:"pieces"`
	Channels   string `json:"channels"`
	Recipients string `json:"recipients"`
	Clusters   string `json:"clusters"`
	About      string `json:"about"`
	Audit      int64  `json:"audit"`
	// RefusedAddr and RefusedCode are the recipient the relay refused and its SMTP code, when it refused one (empty, 0: none).
	RefusedAddr string `json:"refused_addr,omitempty"`
	RefusedCode int    `json:"refused_code,omitempty"`
	// Template is that of the draft it was made from; empty on the lines written before it was kept.
	Template string `json:"-"`
}

// The states of a sent message.
const (
	MessageSending   = "sending"
	MessageDelivered = "sent"
	MessageFailed    = "failed"
	MessageUnknown   = "unknown"
)

const messageSentColumns = `id, draft, author, state, reason, detail, at_ms, subject, text, pieces, channels, recipients, clusters, about, audit, refused_addr, refused_code, template`

func scanMessageSent(r interface{ Scan(...any) error }) (MessageSent, error) {
	var m MessageSent
	err := r.Scan(&m.ID, &m.Draft, &m.Author, &m.State, &m.Reason, &m.Detail, &m.At, &m.Subject, &m.Text, &m.Pieces, &m.Channels, &m.Recipients, &m.Clusters, &m.About, &m.Audit, &m.RefusedAddr, &m.RefusedCode, &m.Template)
	return m, err
}

// BeginMessageSent writes the line of a message about to be sent, in state sending and stamped with now, and returns it with its id.
func (s *Store) BeginMessageSent(ctx context.Context, m MessageSent) (MessageSent, error) {
	return m, s.insertMessageSent(ctx, s.Meta, &m)
}

// sqlExec is what a database and a transaction both give.
type sqlExec interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func (s *Store) insertMessageSent(ctx context.Context, x sqlExec, p *MessageSent) error {
	m := *p
	m.State, m.Reason, m.Detail = MessageSending, "", ""
	m.At = s.clock.Now().UnixMilli()
	res, err := x.ExecContext(ctx, `INSERT INTO message_sent(draft, author, state, at_ms, subject, text, pieces, channels, recipients, clusters, about, audit, template)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`, m.Draft, m.Author, m.State, m.At, m.Subject, m.Text, m.Pieces, m.Channels, m.Recipients, m.Clusters, m.About, m.Audit, m.Template)
	if err == nil {
		m.ID, err = res.LastInsertId()
	}
	if err == nil {
		*p = m
	}
	return err
}

// FinishMessageSent ends a line that is sending: state is sent, failed or unknown, with the reason and detail of a failure, and the
// recipient the relay refused with its SMTP code when it refused one (empty, 0 otherwise).
// ErrNotFound when there is no such line, ErrStale when it is not sending any more (an end is written once).
func (s *Store) FinishMessageSent(ctx context.Context, id int64, state, reason, detail, refusedAddr string, refusedCode int) error {
	res, err := s.Meta.ExecContext(ctx, `UPDATE message_sent SET state = ?, reason = ?, detail = ?, refused_addr = ?, refused_code = ? WHERE id = ? AND state = ?`, state, reason, detail, refusedAddr, refusedCode, id, MessageSending)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.MessageSent(ctx, id); err != nil {
			return err
		}
		return ErrStale
	}
	return nil
}

// MessageSent reads one line, ErrNotFound when there is none.
func (s *Store) MessageSent(ctx context.Context, id int64) (MessageSent, error) {
	m, err := scanMessageSent(s.rdb.QueryRowContext(ctx, `SELECT `+messageSentColumns+` FROM message_sent WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrNotFound
	}
	return m, err
}

// MessageSents lists the lines at or after sinceMs, the last first, at most limit (0: all). The caller keeps what its reader may see.
func (s *Store) MessageSents(ctx context.Context, sinceMs int64, limit int) ([]MessageSent, error) {
	if limit <= 0 {
		limit = -1
	}
	out := []MessageSent{}
	err := queryRows(ctx, s.rdb, `SELECT `+messageSentColumns+` FROM message_sent WHERE at_ms >= ? ORDER BY at_ms DESC, id DESC LIMIT ?`,
		[]any{sinceMs, limit}, func(r *sql.Rows) error {
			m, err := scanMessageSent(r)
			if err == nil {
				out = append(out, m)
			}
			return err
		})
	return out, err
}

// MessageSendsUnknown turns every line still sending into unknown, with the reason given: Koncierge stopped between the audit and the
// answer of the relay, so nobody knows. Called at the start; returns how many. Nothing is sent again.
func (s *Store) MessageSendsUnknown(ctx context.Context, reason string) (int64, error) {
	res, err := s.Meta.ExecContext(ctx, `UPDATE message_sent SET state = ?, reason = ? WHERE state = ?`, MessageUnknown, reason, MessageSending)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// SendingLine is a line that was still sending, as MessageSendsUnknownLines found it: the entry of the journal to complete and the
// recipients (JSON) to say.
type SendingLine struct {
	ID, Audit  int64
	Recipients string
}

// MessageSendsUnknownLines is MessageSendsUnknown that also gives the lines it changed.
func (s *Store) MessageSendsUnknownLines(ctx context.Context, reason string) ([]SendingLine, error) {
	rows, err := s.Meta.QueryContext(ctx, `UPDATE message_sent SET state = ?, reason = ? WHERE state = ? RETURNING id, audit, recipients`, MessageUnknown, reason, MessageSending)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SendingLine
	for rows.Next() {
		var l SendingLine
		if err := rows.Scan(&l.ID, &l.Audit, &l.Recipients); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// PruneMessageSent removes the lines older than beforeMs and returns how many; a line whose draft is still kept stays, since the draft
// reads from it that it was sent.
func (s *Store) PruneMessageSent(ctx context.Context, beforeMs int64) (int64, error) {
	res, err := s.Meta.ExecContext(ctx, `DELETE FROM message_sent WHERE at_ms < ? AND draft NOT IN (SELECT id FROM message_draft)`, beforeMs)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// MessageSendingLines lists the lines still sending (the entry of the journal to complete, the recipients), without changing them.
func (s *Store) MessageSendingLines(ctx context.Context) ([]SendingLine, error) {
	var out []SendingLine
	err := queryRows(ctx, s.Meta, `SELECT id, audit, recipients FROM message_sent WHERE state = ? ORDER BY id`, []any{MessageSending}, func(r *sql.Rows) error {
		var l SendingLine
		if err := r.Scan(&l.ID, &l.Audit, &l.Recipients); err != nil {
			return err
		}
		out = append(out, l)
		return nil
	})
	return out, err
}

// MessageSentHeads lists the lines before the cursor (at before beforeMs, or at beforeMs with an id under beforeID; 0, 0: from the last), the
// last first, at most n, since sinceMs, WITHOUT their texts: enough to know who reads them. MessageSent gives a whole line.
func (s *Store) MessageSentHeads(ctx context.Context, sinceMs, beforeMs, beforeID int64, n int) ([]MessageSent, error) {
	if beforeMs == 0 {
		beforeMs, beforeID = math.MaxInt64, math.MaxInt64
	}
	out := []MessageSent{}
	err := queryRows(ctx, s.rdb, `SELECT id, author, at_ms, clusters, state, channels, reason, refused_code FROM message_sent WHERE at_ms >= ? AND (at_ms < ? OR (at_ms = ? AND id < ?))
		ORDER BY at_ms DESC, id DESC LIMIT ?`, []any{sinceMs, beforeMs, beforeMs, beforeID, n}, func(r *sql.Rows) error {
		var m MessageSent
		if err := r.Scan(&m.ID, &m.Author, &m.At, &m.Clusters, &m.State, &m.Channels, &m.Reason, &m.RefusedCode); err != nil {
			return err
		}
		out = append(out, m)
		return nil
	})
	return out, err
}
