package store

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"unicode/utf8"
)

// MessagePiece is a photo of a draft: what a screen showed, frozen when it was taken. Clusters is a JSON list of 0 to 2 ids and Roles
// the author's role on each at that time (the routes fill and check them); Facts is JSON (title lines and bars as the screen made
// them). The image, a checked PNG, is read apart. The store keeps what it is given and bounds the sizes.
type MessagePiece struct {
	ID       int64  `json:"id"`
	Draft    int64  `json:"draft"`
	Pos      int    `json:"pos"`
	Kept     bool   `json:"kept"`
	Kind     string `json:"kind"`
	Clusters string `json:"clusters"`
	Roles    string `json:"roles"`
	Object   string `json:"object"`
	At       int64  `json:"at"`
	Title    string `json:"title"`
	Note     string `json:"note"`
	Facts    string `json:"facts"`
	Link     string `json:"link"`
	HasImage bool   `json:"hasImage"`
	Image    []byte `json:"-"` // given to AddMessagePiece, read by MessagePieceImage
}

// Bounds of a draft's photos.
const (
	MaxMessagePieces    = 12              // per draft
	MaxMessageDraftSize = 4 * 1024 * 1024 // bytes of photos (image, text, facts) per draft
)

// ErrOrder is returned by OrderMessagePieces when the ids are not exactly the photos of the draft.
var ErrOrder = errors.New("not the photos of the draft")

const messagePieceColumns = `id, draft, pos, kept, kind, clusters, roles, object, at_ms, title, note, facts, link, image IS NOT NULL`

func scanMessagePiece(r interface{ Scan(...any) error }) (MessagePiece, error) {
	var p MessagePiece
	err := r.Scan(&p.ID, &p.Draft, &p.Pos, &p.Kept, &p.Kind, &p.Clusters, &p.Roles, &p.Object, &p.At, &p.Title, &p.Note, &p.Facts, &p.Link, &p.HasImage)
	return p, err
}

func pieceSize(p MessagePiece) int {
	return len(p.Image) + len(p.Clusters) + len(p.Roles) + len(p.Object) + len(p.Title) + len(p.Note) + len(p.Facts) + len(p.Link)
}

// touchMessageDraft counts a change of a draft's photos as a change of the draft: new revision, new date, the preview's reading
// forgotten. ErrNotFound when the draft is gone, ErrAlreadySent when it went (the condition is in the statement).
func (s *Store) touchMessageDraft(ctx context.Context, tx *sql.Tx, draft int64) error {
	res, err := tx.ExecContext(ctx, `UPDATE message_draft SET rev = rev + 1, updated_ms = ?, seen_token = '', seen_print = '', seen_rev = 0, seen_ms = 0 WHERE id = ?`+notSentSQL("message_draft.id"),
		s.clock.Now().UnixMilli(), draft)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		var there bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM message_draft WHERE id = ?)`, draft).Scan(&there); err != nil {
			return err
		}
		if there {
			return ErrAlreadySent
		}
		return ErrNotFound
	}
	return nil
}

// AddMessagePiece puts a photo at the end of a draft, kept, and returns it with its id. ErrNotFound when the draft is gone, ErrTooMany
// at MaxMessagePieces photos, ErrTooLong when the draft would pass MaxMessageDraftSize bytes or a note passes MaxMessageChars.
func (s *Store) AddMessagePiece(ctx context.Context, p MessagePiece) (MessagePiece, error) {
	if utf8.RuneCountInString(p.Note) > MaxMessageChars {
		return p, ErrTooLong
	}
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return p, err
	}
	defer tx.Rollback() // no effect after the commit
	if err := s.touchMessageDraft(ctx, tx, p.Draft); err != nil {
		return p, err
	}
	var count, pos int
	var size int64
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(MAX(pos), 0),
		COALESCE(SUM(COALESCE(LENGTH(image), 0) + LENGTH(clusters) + LENGTH(roles) + LENGTH(object) + LENGTH(title) + LENGTH(note) + LENGTH(facts) + LENGTH(link)), 0)
		FROM message_piece WHERE draft = ?`, p.Draft).Scan(&count, &pos, &size); err != nil {
		return p, err
	}
	if count >= MaxMessagePieces {
		return p, ErrTooMany
	}
	if size+int64(pieceSize(p)) > MaxMessageDraftSize {
		return p, ErrTooLong
	}
	p.Pos, p.Kept, p.HasImage = pos+1, true, len(p.Image) > 0
	var img any
	if p.HasImage {
		img = p.Image
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO message_piece(draft, pos, kept, kind, clusters, roles, object, at_ms, title, note, facts, link, image)
		VALUES (?,?,1,?,?,?,?,?,?,?,?,?,?)`, p.Draft, p.Pos, p.Kind, p.Clusters, p.Roles, p.Object, p.At, p.Title, p.Note, p.Facts, p.Link, img)
	if err != nil {
		return p, err
	}
	if p.ID, err = res.LastInsertId(); err != nil {
		return p, err
	}
	p.Image = nil
	return p, tx.Commit()
}

// MessagePieces lists the photos of a draft in their order, without their images.
func (s *Store) MessagePieces(ctx context.Context, draft int64) ([]MessagePiece, error) {
	out := []MessagePiece{}
	err := queryRows(ctx, s.rdb, `SELECT `+messagePieceColumns+` FROM message_piece WHERE draft = ? ORDER BY pos, id`, []any{draft}, func(r *sql.Rows) error {
		p, err := scanMessagePiece(r)
		if err == nil {
			out = append(out, p)
		}
		return err
	})
	return out, err
}

// MessagePieceCounts gives, for each draft of an author that has photos, how many it keeps: one grouped query, not one per draft.
func (s *Store) MessagePieceCounts(ctx context.Context, author string) (map[int64]int, error) {
	out := map[int64]int{}
	err := queryRows(ctx, s.rdb, `SELECT p.draft, COUNT(*) FROM message_piece p JOIN message_draft d ON d.id = p.draft WHERE d.author = ? GROUP BY p.draft`, []any{author}, func(r *sql.Rows) error {
		var id int64
		var n int
		if err := r.Scan(&id, &n); err != nil {
			return err
		}
		out[id] = n
		return nil
	})
	return out, err
}

// MessagePiece reads one photo without its image, ErrNotFound when there is none.
func (s *Store) MessagePiece(ctx context.Context, id int64) (MessagePiece, error) {
	p, err := scanMessagePiece(s.rdb.QueryRowContext(ctx, `SELECT `+messagePieceColumns+` FROM message_piece WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

// MessagePieceImage reads the image of a photo; ErrNotFound when the photo is gone or has none.
func (s *Store) MessagePieceImage(ctx context.Context, id int64) ([]byte, error) {
	var img []byte
	err := s.rdb.QueryRowContext(ctx, `SELECT image FROM message_piece WHERE id = ?`, id).Scan(&img)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && len(img) == 0) {
		return nil, ErrNotFound
	}
	return img, err
}

// SetMessagePiece ticks or unticks a photo (kept) and sets its note; nil keeps a field. ErrNotFound when it is gone, ErrTooLong over
// MaxMessageChars or over the size of the draft. The draft counts it as a change.
func (s *Store) SetMessagePiece(ctx context.Context, id int64, kept *bool, note *string) (MessagePiece, error) {
	if note != nil && utf8.RuneCountInString(*note) > MaxMessageChars {
		return MessagePiece{}, ErrTooLong
	}
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return MessagePiece{}, err
	}
	defer tx.Rollback() // no effect after the commit
	var draft int64
	if err := tx.QueryRowContext(ctx, `SELECT draft FROM message_piece WHERE id = ?`, id).Scan(&draft); errors.Is(err, sql.ErrNoRows) {
		return MessagePiece{}, ErrNotFound
	} else if err != nil {
		return MessagePiece{}, err
	}
	if kept != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE message_piece SET kept = ? WHERE id = ?`, *kept, id); err != nil {
			return MessagePiece{}, err
		}
	}
	if note != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE message_piece SET note = ? WHERE id = ?`, *note, id); err != nil {
			return MessagePiece{}, err
		}
		var size int64
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(COALESCE(LENGTH(image), 0) + LENGTH(clusters) + LENGTH(roles) + LENGTH(object) + LENGTH(title) + LENGTH(note) + LENGTH(facts) + LENGTH(link)), 0)
			FROM message_piece WHERE draft = ?`, draft).Scan(&size); err != nil {
			return MessagePiece{}, err
		}
		if size > MaxMessageDraftSize {
			return MessagePiece{}, ErrTooLong
		}
	}
	if err := s.touchMessageDraft(ctx, tx, draft); err != nil {
		return MessagePiece{}, err
	}
	p, err := scanMessagePiece(tx.QueryRowContext(ctx, `SELECT `+messagePieceColumns+` FROM message_piece WHERE id = ?`, id))
	if err != nil {
		return p, err
	}
	return p, tx.Commit()
}

// OrderMessagePieces puts the photos of a draft in the order of ids, which must be exactly its photos (ErrOrder otherwise).
func (s *Store) OrderMessagePieces(ctx context.Context, draft int64, ids []int64) error {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // no effect after the commit
	var have []int64
	rows, err := tx.QueryContext(ctx, `SELECT id FROM message_piece WHERE draft = ?`, draft)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		have = append(have, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	want := append([]int64(nil), ids...)
	sort.Slice(have, func(i, j int) bool { return have[i] < have[j] })
	sort.Slice(want, func(i, j int) bool { return want[i] < want[j] })
	if len(have) != len(want) {
		return ErrOrder
	}
	for i := range have {
		if have[i] != want[i] || (i > 0 && want[i] == want[i-1]) {
			return ErrOrder
		}
	}
	for pos, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE message_piece SET pos = ? WHERE id = ?`, pos+1, id); err != nil {
			return err
		}
	}
	if err := s.touchMessageDraft(ctx, tx, draft); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteMessagePiece removes a photo, ErrNotFound when it is gone.
func (s *Store) DeleteMessagePiece(ctx context.Context, id int64) error {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // no effect after the commit
	var draft int64
	if err := tx.QueryRowContext(ctx, `SELECT draft FROM message_piece WHERE id = ?`, id).Scan(&draft); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM message_piece WHERE id = ?`, id); err != nil {
		return err
	}
	if err := s.touchMessageDraft(ctx, tx, draft); err != nil {
		return err
	}
	return tx.Commit()
}
