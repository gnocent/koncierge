package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
)

func TestMessageDraftWriteReadList(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	if got, err := st.MessageDrafts(ctx, "alice"); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty: %#v %v", got, err)
	}
	a, err := st.AddMessageDraft(ctx, MessageDraft{Author: "alice", Lang: "fr", Subject: "Retard de billing-sink", Body: "la partition 7", Channels: `["team:pay"]`})
	if err != nil || a.ID == 0 || a.Rev != 1 || a.Created != t0.UnixMilli() {
		t.Fatalf("added: %+v %v", a, err)
	}
	clk.Advance(time.Hour)
	b, _ := st.AddMessageDraft(ctx, MessageDraft{Author: "alice", Lang: "en"})
	st.AddMessageDraft(ctx, MessageDraft{Author: "bob", Lang: "en"})
	list, _ := st.MessageDrafts(ctx, "alice")
	if len(list) != 2 || list[0].ID != b.ID || list[1].ID != a.ID {
		t.Errorf("own drafts, last changed first: %+v", list)
	}
	if got, _ := st.MessageDraft(ctx, a.ID); got.Subject != "Retard de billing-sink" || got.Channels != `["team:pay"]` {
		t.Errorf("read: %+v", got)
	}
	if _, err := st.MessageDraft(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing: %v", err)
	}
}

func TestMessageDraftBounds(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	if _, err := st.AddMessageDraft(ctx, MessageDraft{Author: "a", Lang: "en", Body: strings.Repeat("é", MaxMessageChars)}); err != nil {
		t.Errorf("at the bound (characters, not bytes): %v", err)
	}
	if _, err := st.AddMessageDraft(ctx, MessageDraft{Author: "a", Lang: "en", Body: strings.Repeat("é", MaxMessageChars+1)}); !errors.Is(err, ErrTooLong) {
		t.Errorf("body over: %v", err)
	}
	if _, err := st.AddMessageDraft(ctx, MessageDraft{Author: "a", Lang: "en", Subject: strings.Repeat("x", MaxMessageChars+1)}); !errors.Is(err, ErrTooLong) {
		t.Errorf("subject over: %v", err)
	}
	for i := 2; i <= MaxMessageDrafts; i++ { // one is kept already
		if _, err := st.AddMessageDraft(ctx, MessageDraft{Author: "a", Lang: "en"}); err != nil {
			t.Fatalf("draft %d: %v", i, err)
		}
	}
	if _, err := st.AddMessageDraft(ctx, MessageDraft{Author: "a", Lang: "en"}); !errors.Is(err, ErrTooMany) {
		t.Errorf("21st draft: %v", err)
	}
	if _, err := st.AddMessageDraft(ctx, MessageDraft{Author: "b", Lang: "en"}); err != nil {
		t.Errorf("another author has its own count: %v", err)
	}
}

func TestMessageDraftRevisionAndSeen(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	d, _ := st.AddMessageDraft(ctx, MessageDraft{Author: "alice", Lang: "en", Subject: "one"})
	if err := st.SetMessageDraftSeen(ctx, d.ID, d.Rev, "hash", "print"); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.MessageDraft(ctx, d.ID); got.SeenToken != "hash" || got.SeenPrint != "print" || got.SeenRev != 1 {
		t.Errorf("seen: %+v", got)
	}
	clk.Advance(time.Minute)
	u, err := st.UpdateMessageDraft(ctx, d.ID, 1, MessageDraft{Lang: "en", Subject: "two"})
	if err != nil || u.Rev != 2 || u.Subject != "two" || u.Updated != t0.Add(time.Minute).UnixMilli() || u.SeenToken != "" || u.SeenRev != 0 {
		t.Fatalf("update forgets the reading: %+v %v", u, err)
	}
	if _, err := st.UpdateMessageDraft(ctx, d.ID, 1, MessageDraft{Lang: "en", Subject: "late"}); !errors.Is(err, ErrStale) {
		t.Errorf("old revision: %v", err)
	}
	if err := st.SetMessageDraftSeen(ctx, d.ID, 1, "h", "p"); !errors.Is(err, ErrStale) {
		t.Errorf("seen on an old revision: %v", err)
	}
	if _, err := st.UpdateMessageDraft(ctx, 999, 1, MessageDraft{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing: %v", err)
	}
	if _, err := st.UpdateMessageDraft(ctx, d.ID, 2, MessageDraft{Body: strings.Repeat("x", MaxMessageChars+1)}); !errors.Is(err, ErrTooLong) {
		t.Errorf("over: %v", err)
	}
}

func TestMessageDraftDeleteAndPurge(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	old, _ := st.AddMessageDraft(ctx, MessageDraft{Author: "alice", Lang: "en"})
	gone, _ := st.AddMessageDraft(ctx, MessageDraft{Author: "alice", Lang: "en"})
	if err := st.DeleteMessageDraft(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteMessageDraft(ctx, gone.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("twice: %v", err)
	}
	clk.Advance(29 * 24 * time.Hour)
	fresh, _ := st.AddMessageDraft(ctx, MessageDraft{Author: "alice", Lang: "en"})
	clk.Advance(2 * 24 * time.Hour) // old: 31 days, fresh: 2 days
	if n, err := st.PurgeMessageDrafts(ctx, clk.Now().UnixMilli()-MessageDraftKeptMs); err != nil || n != 1 {
		t.Fatalf("purged %d %v", n, err)
	}
	if _, err := st.MessageDraft(ctx, old.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("old kept: %v", err)
	}
	if _, err := st.MessageDraft(ctx, fresh.ID); err != nil {
		t.Errorf("fresh purged: %v", err)
	}
}

// A base made before the tables takes them at the next opening, and keeps what it had. The column added to the sessions after them is
// dropped too, since the rewind replays every later step.
func TestMessageDraftMigratesAnOlderBase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	clk := clock.NewManual(t0)
	st, err := Open(ctx, dir, clk)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddNote(ctx, Note{Title: "kept", Author: "alice"}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`DROP TABLE message_draft`, `DROP TABLE message_piece`, `DROP TABLE message_sent`, `DROP TABLE dashboard_version`, `ALTER TABLE session DROP COLUMN role_origin`, `ALTER TABLE alert_episode DROP COLUMN measures`, `ALTER TABLE operation_unit DROP COLUMN marked_at`, `PRAGMA user_version = ` + itoa(messageStep(t))} {
		if _, err := st.Meta.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	st.Close()
	st, err = Open(ctx, dir, clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if notes, _ := st.Notes(ctx, NoteFilter{}); len(notes) != 1 {
		t.Errorf("notes lost: %v", notes)
	}
	if _, err := st.AddMessageDraft(ctx, MessageDraft{Author: "a", Lang: "en"}); err != nil {
		t.Errorf("table missing: %v", err)
	}
}

// Of two calls that read the same draft, one consumes its reading: the other, whose token the draft no longer holds, writes nothing.
func TestAuditBeginOnceDraftTakesTheReadingBackOrWritesNothing(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	d, _ := st.AddMessageDraft(ctx, MessageDraft{Author: "alice", Lang: "en", Subject: "s"})
	if err := st.SetMessageDraftSeen(ctx, d.ID, d.Rev, "tok-1", "p"); err != nil {
		t.Fatal(err)
	}
	// previewed again in the other tab: the draft holds tok-2
	if err := st.SetMessageDraftSeen(ctx, d.ID, d.Rev, "tok-2", "p"); err != nil {
		t.Fatal(err)
	}
	before, _ := st.Audits(ctx, 10, 0)
	if _, err := st.AuditBeginOnceDraft(ctx, "alice", "message.send.started", "", nil, "tok-1", "message:1", d.ID, "tok-1", nil); !errors.Is(err, ErrStale) {
		t.Fatalf("a token the draft no longer holds: %v", err)
	}
	if after, _ := st.Audits(ctx, 10, 0); len(after) != len(before) {
		t.Errorf("an entry was written")
	}
	if _, err := st.ExecTokenOf(ctx, "tok-1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("the token was consumed: %v", err)
	}
	// the holder consumes it once, and the reading is gone from the draft
	if _, err := st.AuditBeginOnceDraft(ctx, "alice", "message.send.started", "", nil, "tok-2", "message:1", d.ID, "tok-2", nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.MessageDraft(ctx, d.ID); got.SeenToken != "" {
		t.Errorf("reading kept: %q", got.SeenToken)
	}
	if _, err := st.AuditBeginOnceDraft(ctx, "alice", "message.send.started", "", nil, "tok-2", "message:1", d.ID, "tok-2", nil); !errors.Is(err, ErrStale) {
		t.Errorf("a second time: %v", err)
	}
}

// messageStep is the index of the migration of the composed message in the list: the version a base has before it.
func messageStep(t *testing.T) int {
	t.Helper()
	for i, step := range metaSchema {
		if strings.Contains(step, "CREATE TABLE message_draft") {
			return i
		}
	}
	t.Fatal("the migration of the composed message is not in the schema")
	return 0
}
