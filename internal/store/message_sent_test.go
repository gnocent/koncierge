package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
)

func sentLine(author, subject string) MessageSent {
	return MessageSent{Author: author, Subject: subject, Text: "text of " + subject, Pieces: `[]`, Channels: `["team:pay"]`, Recipients: `["pay@example.test"]`, Clusters: `["prod"]`, Audit: 7}
}

func TestMessageSentBeginFinishList(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	a, err := st.BeginMessageSent(ctx, sentLine("alice", "one"))
	if err != nil || a.ID == 0 || a.State != MessageSending || a.At != t0.UnixMilli() {
		t.Fatalf("begun: %+v %v", a, err)
	}
	clk.Advance(time.Hour)
	b, _ := st.BeginMessageSent(ctx, sentLine("bob", "two"))
	if err := st.FinishMessageSent(ctx, a.ID, MessageDelivered, "", "", "", 0); err != nil {
		t.Fatal(err)
	}
	if err := st.FinishMessageSent(ctx, b.ID, MessageFailed, "refused", "550 no such user", "oncall@example", 550); err != nil {
		t.Fatal(err)
	}
	if err := st.FinishMessageSent(ctx, a.ID, MessageFailed, "x", "y", "", 0); !errors.Is(err, ErrStale) {
		t.Errorf("an end is written once: %v", err)
	}
	if err := st.FinishMessageSent(ctx, 999, MessageFailed, "", "", "", 0); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing: %v", err)
	}
	if got, _ := st.MessageSent(ctx, a.ID); got.State != MessageDelivered || got.Reason != "" || got.Audit != 7 || got.Text != "text of one" {
		t.Errorf("read: %+v", got)
	}
	if got, _ := st.MessageSent(ctx, b.ID); got.State != MessageFailed || got.Reason != "refused" || got.Detail != "550 no such user" || got.RefusedAddr != "oncall@example" || got.RefusedCode != 550 {
		t.Errorf("failed: %+v", got)
	}
	list, _ := st.MessageSents(ctx, 0, 0)
	if len(list) != 2 || list[0].ID != b.ID {
		t.Errorf("last first: %+v", list)
	}
	if list, _ := st.MessageSents(ctx, t0.Add(time.Minute).UnixMilli(), 0); len(list) != 1 || list[0].ID != b.ID {
		t.Errorf("since: %+v", list)
	}
	if list, _ := st.MessageSents(ctx, 0, 1); len(list) != 1 {
		t.Errorf("limit: %+v", list)
	}
}

func TestMessageSendingBecomesUnknownAtStart(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	cut, _ := st.BeginMessageSent(ctx, sentLine("alice", "cut"))
	done, _ := st.BeginMessageSent(ctx, sentLine("alice", "done"))
	st.FinishMessageSent(ctx, done.ID, MessageDelivered, "", "", "", 0)
	if n, err := st.MessageSendsUnknown(ctx, "stopped"); err != nil || n != 1 {
		t.Fatalf("unknown %d %v", n, err)
	}
	if got, _ := st.MessageSent(ctx, cut.ID); got.State != MessageUnknown || got.Reason != "stopped" {
		t.Errorf("cut: %+v", got)
	}
	if got, _ := st.MessageSent(ctx, done.ID); got.State != MessageDelivered {
		t.Errorf("done: %+v", got)
	}
	if n, _ := st.MessageSendsUnknown(ctx, "stopped"); n != 0 {
		t.Errorf("twice: %d", n)
	}
}

func TestMessageSentPrune(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	old, _ := st.BeginMessageSent(ctx, sentLine("alice", "old"))
	clk.Advance(10 * 24 * time.Hour)
	young, _ := st.BeginMessageSent(ctx, sentLine("alice", "young"))
	if n, err := st.PruneMessageSent(ctx, clk.Now().Add(-5*24*time.Hour).UnixMilli()); err != nil || n != 1 {
		t.Fatalf("pruned %d %v", n, err)
	}
	if _, err := st.MessageSent(ctx, old.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("old kept: %v", err)
	}
	if _, err := st.MessageSent(ctx, young.ID); err != nil {
		t.Errorf("young pruned: %v", err)
	}
}

// The draft that went, or may have gone, reads it from the log (the line's id, its state and the time it began); one whose send failed does not.
func TestMessageSentMarksTheDraft(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	mk := func() MessageDraft {
		d, err := st.AddMessageDraft(ctx, MessageDraft{Author: "alice", Lang: "fr"})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	sentD, unknownD, failedD, plain := mk(), mk(), mk(), mk()
	end := func(d MessageDraft, state string) MessageSent {
		l := sentLine("alice", "s")
		l.Draft = d.ID
		l, err := st.BeginMessageSent(ctx, l)
		if err != nil {
			t.Fatal(err)
		}
		clk.Advance(time.Minute)
		if err := st.FinishMessageSent(ctx, l.ID, state, "", "", "", 0); err != nil {
			t.Fatal(err)
		}
		return l
	}
	l := end(sentD, MessageDelivered)
	end(unknownD, MessageUnknown)
	end(failedD, MessageFailed)
	got, _ := st.MessageDraft(ctx, sentD.ID)
	if got.SentID != l.ID || got.SentState != MessageDelivered || got.SentMs != clk.Now().UnixMilli()-3*60*1000 {
		t.Errorf("sent draft: id %d (want %d), ms %d", got.SentID, l.ID, got.SentMs)
	}
	if got, _ = st.MessageDraft(ctx, unknownD.ID); got.SentMs == 0 || got.SentID == 0 || got.SentState != MessageUnknown {
		t.Errorf("unknown counts as perhaps gone: %+v", got)
	}
	for _, d := range []MessageDraft{failedD, plain} {
		if got, _ = st.MessageDraft(ctx, d.ID); got.SentMs != 0 || got.SentID != 0 || got.SentState != "" {
			t.Errorf("a draft that did not go stays unmarked: %+v", got)
		}
	}
}

// The journal keeps the lines of the drafts that are still kept: the draft reads from them that it was sent.
func TestPruneMessageSentKeepsTheLineOfAKeptDraft(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	d, _ := st.AddMessageDraft(ctx, MessageDraft{Author: "alice", Lang: "fr"})
	l := sentLine("alice", "s")
	l.Draft = d.ID
	l, _ = st.BeginMessageSent(ctx, l)
	st.FinishMessageSent(ctx, l.ID, MessageDelivered, "", "", "", 0)
	clk.Advance(time.Hour)
	if n, err := st.PruneMessageSent(ctx, clk.Now().UnixMilli()); err != nil || n != 0 {
		t.Fatalf("pruned %d, %v", n, err)
	}
	if got, _ := st.MessageDraft(ctx, d.ID); got.SentID != l.ID {
		t.Errorf("the draft lost its sent state: %+v", got)
	}
	st.DeleteMessageDraft(ctx, d.ID)
	if n, _ := st.PruneMessageSent(ctx, clk.Now().UnixMilli()); n != 1 {
		t.Errorf("pruned %d once the draft is gone", n)
	}
}

// The number of an erased draft is never given again: the lines of the log that name it would make the new draft look sent.
func TestMessageDraftNumberOfAnErasedDraftIsNotReused(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	d, _ := st.AddMessageDraft(ctx, MessageDraft{Author: "alice", Lang: "fr"})
	l := sentLine("alice", "s")
	l.Draft = d.ID
	l, _ = st.BeginMessageSent(ctx, l)
	st.FinishMessageSent(ctx, l.ID, MessageDelivered, "", "", "", 0)
	st.DeleteMessageDraft(ctx, d.ID)
	n, _ := st.AddMessageDraft(ctx, MessageDraft{Author: "alice", Lang: "fr"})
	if n.ID == d.ID {
		t.Fatalf("number %d given again", n.ID)
	}
	if got, _ := st.MessageDraft(ctx, n.ID); got.SentState != "" || got.SentID != 0 {
		t.Errorf("a new draft reads as sent: %+v", got)
	}
}

// A base of before the template keeps its lines, which say none.
func TestSentTemplateMigrationOfAnOlderBase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	step := slices.IndexFunc(metaSchema, func(q string) bool { return strings.Contains(q, "CREATE TABLE message_sent_new") })
	db, err := sql.Open("sqlite", filepath.Join(dir, "meta.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db, metaSchema[:step]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO message_sent(draft, author, state, at_ms, subject, text, pieces, channels, recipients, clusters, audit, refused_code)
		VALUES (3,'alice','sent',5,'old','t','[]','[]','[]','[]',7,550)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	st, err := Open(ctx, dir, clock.NewManual(t0))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	old, err := st.MessageSent(ctx, 1)
	if err != nil || old.Subject != "old" || old.Draft != 3 || old.RefusedCode != 550 || old.Template != "" {
		t.Errorf("old line: %+v %v", old, err)
	}
	line := sentLine("alice", "new")
	line.Template = "incident"
	m, err := st.BeginMessageSent(ctx, line)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := st.MessageSent(ctx, m.ID); err != nil || got.Template != "incident" {
		t.Errorf("new line: %+v %v", got, err)
	}
}
