package store

import (
	"context"
	"errors"
	"testing"
)

func sendingFor(draft int64) MessageSent {
	return MessageSent{Draft: draft, Author: "alice", Subject: "s", Text: "t", Pieces: "[]", Channels: "[]", Recipients: "[]", Clusters: "[]"}
}

// Every write of a draft or of its photos refuses a draft that has a line which did not fail, in its own statement: the draft the
// write found free a moment ago may have begun to go since.
func TestMessageWritesRefuseAGoneDraftInTheStatement(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	d, _ := st.AddMessageDraft(ctx, MessageDraft{Author: "alice", Lang: "en", Subject: "s"})
	p, err := st.AddMessagePiece(ctx, MessagePiece{Draft: d.ID, Kind: "topic", Clusters: "[]", Roles: "{}", At: 1, Title: "t", Facts: "{}"})
	if err != nil {
		t.Fatal(err)
	}
	line, err := st.BeginMessageSent(ctx, sendingFor(d.ID))
	if err != nil {
		t.Fatal(err)
	}
	before, _ := st.MessageDraft(ctx, d.ID)
	yes := false
	note := "late"
	for name, err := range map[string]error{
		"update": func() error {
			_, err := st.UpdateMessageDraft(ctx, d.ID, before.Rev, MessageDraft{Lang: "en", Subject: "late"})
			return err
		}(),
		"add": func() error {
			_, err := st.AddMessagePiece(ctx, MessagePiece{Draft: d.ID, Kind: "topic", Clusters: "[]", Roles: "{}", At: 1, Title: "t", Facts: "{}"})
			return err
		}(),
		"set":    func() error { _, err := st.SetMessagePiece(ctx, p.ID, &yes, &note); return err }(),
		"order":  st.OrderMessagePieces(ctx, d.ID, []int64{p.ID}),
		"delete": st.DeleteMessagePiece(ctx, p.ID),
	} {
		if !errors.Is(err, ErrAlreadySent) {
			t.Errorf("%s: %v", name, err)
		}
	}
	after, _ := st.MessageDraft(ctx, d.ID)
	if after.Rev != before.Rev || after.Subject != "s" {
		t.Errorf("the draft changed: %+v", after)
	}
	if ps, _ := st.MessagePieces(ctx, d.ID); len(ps) != 1 || !ps[0].Kept {
		t.Errorf("the photos changed: %+v", ps)
	}
	// a send that failed leaves the draft free again
	if err := st.FinishMessageSent(ctx, line.ID, MessageFailed, "relay", "", "", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateMessageDraft(ctx, d.ID, before.Rev, MessageDraft{Lang: "en", Subject: "again"}); err != nil {
		t.Errorf("after a failed send: %v", err)
	}
}

// The token is consumed and the line enters sending in one write: a second token of the same draft finds the line and writes nothing; a
// failed line lets the draft be sent again.
func TestAuditBeginOnceDraftEntersTheLineInTheSameWrite(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	d, _ := st.AddMessageDraft(ctx, MessageDraft{Author: "alice", Lang: "en", Subject: "s"})
	seen := func(tok string) {
		t.Helper()
		if err := st.SetMessageDraftSeen(ctx, d.ID, d.Rev, tok, "p"); err != nil {
			t.Fatal(err)
		}
	}
	seen("tok-1")
	line := sendingFor(d.ID)
	entry, err := st.AuditBeginOnceDraft(ctx, "alice", "a", "", nil, "tok-1", "message:1", d.ID, "tok-1", &line)
	if err != nil || line.ID == 0 || line.Audit != entry || line.State != MessageSending {
		t.Fatalf("first: %v %+v entry %d", err, line, entry)
	}
	if got, _ := st.MessageDraft(ctx, d.ID); got.SentState != MessageSending || got.SentID != line.ID {
		t.Errorf("the draft does not read the line: %+v", got)
	}
	// the other tab previewed again and sends before the first line is finished
	seen("tok-2")
	audits, _ := st.Audits(ctx, 10, 0)
	second := sendingFor(d.ID)
	if _, err := st.AuditBeginOnceDraft(ctx, "alice", "a", "", nil, "tok-2", "message:1", d.ID, "tok-2", &second); !errors.Is(err, ErrAlreadySent) {
		t.Fatalf("second: %v", err)
	}
	if after, _ := st.Audits(ctx, 10, 0); len(after) != len(audits) {
		t.Errorf("an entry was written")
	}
	if _, err := st.ExecTokenOf(ctx, "tok-2"); !errors.Is(err, ErrNotFound) {
		t.Errorf("the second token was consumed: %v", err)
	}
	if lines, _ := st.MessageSents(ctx, 0, 0); len(lines) != 1 {
		t.Errorf("%d lines", len(lines))
	}
	if err := st.FinishMessageSent(ctx, line.ID, MessageFailed, "relay", "", "", 0); err != nil {
		t.Fatal(err)
	}
	third := sendingFor(d.ID)
	if _, err := st.AuditBeginOnceDraft(ctx, "alice", "a", "", nil, "tok-2", "message:1", d.ID, "tok-2", &third); err != nil || third.ID == 0 {
		t.Errorf("after a failed line: %v %+v", err, third)
	}
}

// The number of a photo is never given again: a screen that kept the number of an erased photo does not touch another.
func TestMessagePieceNumbersAreNeverReused(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	d, _ := st.AddMessageDraft(ctx, MessageDraft{Author: "alice", Lang: "en", Subject: "s"})
	mk := func() MessagePiece {
		p, err := st.AddMessagePiece(ctx, MessagePiece{Draft: d.ID, Kind: "topic", Clusters: "[]", Roles: "{}", At: 1, Title: "t", Facts: "{}"})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	a := mk()
	if err := st.DeleteMessagePiece(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if b := mk(); b.ID == a.ID {
		t.Errorf("the number %d was given again", b.ID)
	}
}

// The heads of the journal come by cursor, the last first, without the texts and without the end of the page lost on equal dates.
func TestMessageSentHeadsCursorAndNoText(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	for i := 0; i < 5; i++ { // the clock of the test does not move: the same date for all
		if _, err := st.BeginMessageSent(ctx, sendingFor(0)); err != nil {
			t.Fatal(err)
		}
	}
	var ids []int64
	var curMs, curID int64
	for {
		heads, err := st.MessageSentHeads(ctx, 0, curMs, curID, 2)
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range heads {
			if h.Text != "" || h.Subject != "" {
				t.Errorf("a head carries text: %+v", h)
			}
			ids = append(ids, h.ID)
		}
		if len(heads) < 2 {
			break
		}
		curMs, curID = heads[len(heads)-1].At, heads[len(heads)-1].ID
	}
	if len(ids) != 5 || ids[0] != 5 || ids[4] != 1 {
		t.Errorf("ids: %v", ids)
	}
}

func TestExecTokenOfAudit(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	entry, err := st.AuditBeginOnce(ctx, "alice", "a", "", nil, "tok-x", "message:1")
	if err != nil {
		t.Fatal(err)
	}
	if tok, err := st.ExecTokenOfAudit(ctx, entry); err != nil || tok.ID != "tok-x" {
		t.Errorf("%v %+v", err, tok)
	}
	if _, err := st.ExecTokenOfAudit(ctx, entry+9); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown: %v", err)
	}
}
