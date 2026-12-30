package store

import (
	"context"
	"database/sql"
	"errors"
	"unicode/utf8"
)

// MessageDraft is a composed message in the making, private to its author. Channels and About are JSON kept as given (the routes check
// them). The Seen fields are the one reading the preview made: the hash of its token, the print of what it showed, the revision it was
// made on and when; send compares them. Content never leaves the author's drafts.
type MessageDraft struct {
	ID        int64  `json:"id"`
	Author    string `json:"author"`
	Lang      string `json:"lang"`
	Template  string `json:"template"`
	Subject   string `json:"subject"`
	Body      string `json:"body"`
	Channels  string `json:"channels"`
	About     string `json:"about"`
	SeenToken string `json:"-"`
	SeenPrint string `json:"-"`
	SeenRev   int64  `json:"-"`
	SeenMs    int64  `json:"-"`
	Rev       int64  `json:"rev"`
	Created   int64  `json:"created"`
	Updated   int64  `json:"updated"`
	TZ        int    `json:"tz"`   // minutes east of UTC: the offset the author reads the hours with
	Zone      string `json:"zone"` // the name of her zone in the IANA base, when she gave it: it gives each date its own offset; '' on the drafts of before
	// SentMs, SentID and SentState come from the log, not from the draft: the last line made from it that did not fail (when it began,
	// its id, its state: sending, sent or unknown). 0, 0 and empty while there is none.
	SentMs    int64  `json:"sent_ms"`
	SentID    int64  `json:"sent_id"`
	SentState string `json:"sent_state"`
}

// Bounds of the drafts.
const (
	MaxMessageDrafts    = 20   // per author
	MaxMessageChars     = 8000 // subject and body, each, in characters
	MessageDraftKeptMs  = 30 * 24 * 3600 * 1000
	maxMessageJSONBytes = 16 * 1024 // channels, about
)

var (
	// ErrTooLong is returned when a text or a list is over its bound.
	ErrTooLong = errors.New("too long")
	// ErrStale is returned when a change names a revision that is no longer the draft's.
	ErrStale = errors.New("stale revision")
	// ErrAlreadySent is returned when a write touches a draft that went, or may have gone (its log has a line that did not fail).
	ErrAlreadySent = errors.New("the draft was sent, or may have been")
)

const messageDraftColumns = `d.id, d.author, d.lang, d.template, d.subject, d.body, d.channels, d.about, d.seen_token, d.seen_print, d.seen_rev, d.seen_ms, d.rev, d.created_ms, d.updated_ms, d.tz_min, d.zone,
	COALESCE(l.at_ms, 0), COALESCE(l.id, 0), COALESCE(l.state, '')`

// messageDraftFrom is the table (as d) with its last line of the log that did not fail (a failed send leaves the draft as it was).
const messageDraftFrom = ` message_draft d LEFT JOIN message_sent l ON l.id = (SELECT MAX(id) FROM message_sent WHERE draft = d.id AND state <> 'failed') `

// notSentSQL is the condition every write of a draft or of its photos carries (the draft is d or the table itself, by id column): no line of
// the log, made from it, that did not fail. It is in the very statement, so a send that begins between a check and the write wins.
func notSentSQL(idExpr string) string {
	return ` AND NOT EXISTS (SELECT 1 FROM message_sent WHERE draft = ` + idExpr + ` AND state <> 'failed') `
}

func scanMessageDraft(r interface{ Scan(...any) error }) (MessageDraft, error) {
	var d MessageDraft
	err := r.Scan(&d.ID, &d.Author, &d.Lang, &d.Template, &d.Subject, &d.Body, &d.Channels, &d.About, &d.SeenToken, &d.SeenPrint, &d.SeenRev, &d.SeenMs, &d.Rev, &d.Created, &d.Updated, &d.TZ, &d.Zone, &d.SentMs, &d.SentID, &d.SentState)
	return d, err
}

func checkDraftBounds(d MessageDraft) error {
	if utf8.RuneCountInString(d.Subject) > MaxMessageChars || utf8.RuneCountInString(d.Body) > MaxMessageChars ||
		len(d.Channels) > maxMessageJSONBytes || len(d.About) > maxMessageJSONBytes {
		return ErrTooLong
	}
	return nil
}

// AddMessageDraft keeps a new draft for its author, at revision 1 and stamped with now; ErrTooMany when the author keeps
// MaxMessageDrafts already, ErrTooLong when a field is over its bound.
func (s *Store) AddMessageDraft(ctx context.Context, d MessageDraft) (MessageDraft, error) {
	if err := checkDraftBounds(d); err != nil {
		return d, err
	}
	d.Rev = 1
	d.Created = s.clock.Now().UnixMilli()
	d.Updated = d.Created
	d.SeenToken, d.SeenPrint, d.SeenRev, d.SeenMs = "", "", 0, 0
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return d, err
	}
	defer tx.Rollback() // no effect after the commit
	var kept int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM message_draft WHERE author = ?`, d.Author).Scan(&kept); err != nil {
		return d, err
	}
	if kept >= MaxMessageDrafts {
		return d, ErrTooMany
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO message_draft(author, lang, template, subject, body, channels, about, rev, created_ms, updated_ms, tz_min, zone)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`, d.Author, d.Lang, d.Template, d.Subject, d.Body, d.Channels, d.About, d.Rev, d.Created, d.Updated, d.TZ, d.Zone)
	if err != nil {
		return d, err
	}
	if d.ID, err = res.LastInsertId(); err != nil {
		return d, err
	}
	return d, tx.Commit()
}

// MessageDraft reads one draft, ErrNotFound when there is none. The caller checks that it is its author's.
func (s *Store) MessageDraft(ctx context.Context, id int64) (MessageDraft, error) {
	d, err := scanMessageDraft(s.rdb.QueryRowContext(ctx, `SELECT `+messageDraftColumns+` FROM`+messageDraftFrom+`WHERE d.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrNotFound
	}
	return d, err
}

// MessageDrafts lists the drafts of an author, the last changed first.
func (s *Store) MessageDrafts(ctx context.Context, author string) ([]MessageDraft, error) {
	out := []MessageDraft{}
	err := queryRows(ctx, s.rdb, `SELECT `+messageDraftColumns+` FROM`+messageDraftFrom+`WHERE d.author = ? ORDER BY d.updated_ms DESC, d.id DESC`,
		[]any{author}, func(r *sql.Rows) error {
			d, err := scanMessageDraft(r)
			if err == nil {
				out = append(out, d)
			}
			return err
		})
	return out, err
}

// UpdateMessageDraft replaces the text fields of a draft when rev is its revision, raises the revision and stamps it with now; the
// reading of the preview is forgotten (what it showed is no longer what the draft says). ErrNotFound when it is gone, ErrStale when
// its revision is another, ErrTooLong over a bound.
func (s *Store) UpdateMessageDraft(ctx context.Context, id, rev int64, d MessageDraft) (MessageDraft, error) {
	if err := checkDraftBounds(d); err != nil {
		return d, err
	}
	res, err := s.Meta.ExecContext(ctx, `UPDATE message_draft SET lang = ?, template = ?, subject = ?, body = ?, channels = ?, about = ?, tz_min = ?, zone = ?,
		seen_token = '', seen_print = '', seen_rev = 0, seen_ms = 0, rev = rev + 1, updated_ms = ? WHERE id = ? AND rev = ?`+notSentSQL("message_draft.id"),
		d.Lang, d.Template, d.Subject, d.Body, d.Channels, d.About, d.TZ, d.Zone, s.clock.Now().UnixMilli(), id, rev)
	if err != nil {
		return d, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		cur, err := s.MessageDraft(ctx, id)
		if err != nil {
			return d, err
		}
		if cur.SentState != "" {
			return d, ErrAlreadySent
		}
		return d, ErrStale
	}
	return s.MessageDraft(ctx, id)
}

// SetMessageDraftSeen keeps the reading a preview made (the hash of its token, the print of what it showed) on the revision rev, at
// now. ErrStale when the draft has moved on since rev; the reading is not kept then.
func (s *Store) SetMessageDraftSeen(ctx context.Context, id, rev int64, tokenHash, print string) error {
	res, err := s.Meta.ExecContext(ctx, `UPDATE message_draft SET seen_token = ?, seen_print = ?, seen_rev = rev, seen_ms = ? WHERE id = ? AND rev = ?`,
		tokenHash, print, s.clock.Now().UnixMilli(), id, rev)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.MessageDraft(ctx, id); err != nil {
			return err
		}
		return ErrStale
	}
	return nil
}

// DeleteMessageDraft removes a draft and its photos, ErrNotFound when it is gone.
func (s *Store) DeleteMessageDraft(ctx context.Context, id int64) error {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // no effect after the commit
	res, err := tx.ExecContext(ctx, `DELETE FROM message_draft WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrNotFound)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM message_piece WHERE draft = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// PurgeMessageDrafts removes the drafts last changed before beforeMs, with their photos, and returns how many.
func (s *Store) PurgeMessageDrafts(ctx context.Context, beforeMs int64) (int64, error) {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() // no effect after the commit
	if _, err := tx.ExecContext(ctx, `DELETE FROM message_piece WHERE draft IN (SELECT id FROM message_draft WHERE updated_ms < ?)`, beforeMs); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM message_draft WHERE updated_ms < ?`, beforeMs)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return n, tx.Commit()
}
