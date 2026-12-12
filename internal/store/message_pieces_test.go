package store

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func newPiece(draft int64, title string) MessagePiece {
	return MessagePiece{Draft: draft, Kind: "group", Clusters: `["prod"]`, Roles: `["operator"]`, Object: "billing-sink", At: t0.UnixMilli(), Title: title, Facts: `{"lines":["lag 4 200"]}`, Link: "/clusters/prod/groups/billing-sink"}
}

func TestMessagePieceAddOrderTickNoteDelete(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	d, _ := st.AddMessageDraft(ctx, MessageDraft{Author: "alice", Lang: "en"})
	png := []byte("\x89PNG\r\n\x1a\nfake")
	with := newPiece(d.ID, "curve")
	with.Image = png
	a, err := st.AddMessagePiece(ctx, with)
	if err != nil || a.ID == 0 || a.Pos != 1 || !a.Kept || !a.HasImage || a.Image != nil {
		t.Fatalf("added: %+v %v", a, err)
	}
	b, _ := st.AddMessagePiece(ctx, newPiece(d.ID, "facts"))
	c, _ := st.AddMessagePiece(ctx, newPiece(d.ID, "more"))
	if b.Pos != 2 || b.HasImage || c.Pos != 3 {
		t.Errorf("positions: %+v %+v", b, c)
	}
	if got, err := st.MessagePieceImage(ctx, a.ID); err != nil || !bytes.Equal(got, png) {
		t.Errorf("image: %q %v", got, err)
	}
	if _, err := st.MessagePieceImage(ctx, b.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("no image: %v", err)
	}
	if _, err := st.AddMessagePiece(ctx, newPiece(999, "x")); !errors.Is(err, ErrNotFound) {
		t.Errorf("no draft: %v", err)
	}

	// A change of a photo is a change of the draft: new revision, new date, and the preview's reading forgotten.
	st.SetMessageDraftSeen(ctx, d.ID, 4, "h", "p") // three photos: revision 4
	clk.Advance(time.Minute)
	no, note := false, "after the restart of b-3"
	p, err := st.SetMessagePiece(ctx, b.ID, &no, &note)
	if err != nil || p.Kept || p.Note != note || p.Title != "facts" {
		t.Fatalf("set: %+v %v", p, err)
	}
	if got, _ := st.MessageDraft(ctx, d.ID); got.Rev != 5 || got.SeenToken != "" || got.Updated != t0.Add(time.Minute).UnixMilli() {
		t.Errorf("draft touched: %+v", got)
	}
	if p, _ := st.SetMessagePiece(ctx, b.ID, nil, nil); p.Kept || p.Note != note {
		t.Errorf("nil keeps: %+v", p)
	}
	if _, err := st.SetMessagePiece(ctx, 999, &no, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing: %v", err)
	}

	if err := st.OrderMessagePieces(ctx, d.ID, []int64{c.ID, a.ID, b.ID}); err != nil {
		t.Fatal(err)
	}
	list, _ := st.MessagePieces(ctx, d.ID)
	if len(list) != 3 || list[0].ID != c.ID || list[1].ID != a.ID || list[2].ID != b.ID || !list[1].HasImage {
		t.Errorf("order: %+v", list)
	}
	for _, bad := range [][]int64{{a.ID, b.ID}, {a.ID, b.ID, c.ID, c.ID}, {a.ID, a.ID, b.ID}, {a.ID, b.ID, 999}} {
		if err := st.OrderMessagePieces(ctx, d.ID, bad); !errors.Is(err, ErrOrder) {
			t.Errorf("order %v: %v", bad, err)
		}
	}
	if err := st.DeleteMessagePiece(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteMessagePiece(ctx, a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("twice: %v", err)
	}
	if list, _ := st.MessagePieces(ctx, d.ID); len(list) != 2 {
		t.Errorf("after delete: %+v", list)
	}
	if next, _ := st.AddMessagePiece(ctx, newPiece(d.ID, "last")); next.Pos != 4 {
		t.Errorf("a new photo goes after the last: %d", next.Pos)
	}
	// The draft takes its photos with it.
	if err := st.DeleteMessageDraft(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := st.MessagePieces(ctx, d.ID); len(list) != 0 {
		t.Errorf("photos left: %+v", list)
	}
}

func TestMessagePieceBounds(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	d, _ := st.AddMessageDraft(ctx, MessageDraft{Author: "alice", Lang: "en"})
	e, _ := st.AddMessageDraft(ctx, MessageDraft{Author: "alice", Lang: "en"})
	for i := 0; i < MaxMessagePieces; i++ {
		if _, err := st.AddMessagePiece(ctx, newPiece(d.ID, "p")); err != nil {
			t.Fatalf("photo %d: %v", i, err)
		}
	}
	if _, err := st.AddMessagePiece(ctx, newPiece(d.ID, "p")); !errors.Is(err, ErrTooMany) {
		t.Errorf("13th photo: %v", err)
	}
	if _, err := st.AddMessagePiece(ctx, newPiece(e.ID, "p")); err != nil {
		t.Errorf("another draft has its own count: %v", err)
	}
	if list, _ := st.MessagePieces(ctx, d.ID); len(list) != MaxMessagePieces {
		t.Errorf("a refused photo is not kept: %d", len(list))
	}

	// 4 MiB per draft, photos together.
	f, _ := st.AddMessageDraft(ctx, MessageDraft{Author: "alice", Lang: "en"})
	big := newPiece(f.ID, "big")
	big.Image = bytes.Repeat([]byte{1}, 1500*1024)
	for i := 0; i < 2; i++ {
		if _, err := st.AddMessagePiece(ctx, big); err != nil {
			t.Fatalf("big %d: %v", i, err)
		}
	}
	if _, err := st.AddMessagePiece(ctx, big); !errors.Is(err, ErrTooLong) {
		t.Errorf("past 4 MiB: %v", err)
	}
	small := newPiece(f.ID, "small")
	small.Image = bytes.Repeat([]byte{1}, 500*1024)
	if _, err := st.AddMessagePiece(ctx, small); err != nil {
		t.Errorf("still room for 500 KiB: %v", err)
	}
	long := strings.Repeat("x", MaxMessageChars+1)
	if _, err := st.SetMessagePiece(ctx, 1, nil, &long); !errors.Is(err, ErrTooLong) {
		t.Errorf("note over: %v", err)
	}
	over := newPiece(f.ID, "n")
	over.Note = long
	if _, err := st.AddMessagePiece(ctx, over); !errors.Is(err, ErrTooLong) {
		t.Errorf("added note over: %v", err)
	}
}

// The counts are those of the drafts of the author asked, not of any other account.
func TestMessagePieceCountsAreThoseOfTheAuthorOnly(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	a1, _ := st.AddMessageDraft(ctx, MessageDraft{Author: "alice", Lang: "en"})
	a2, _ := st.AddMessageDraft(ctx, MessageDraft{Author: "alice", Lang: "en"})
	b1, _ := st.AddMessageDraft(ctx, MessageDraft{Author: "bob", Lang: "en"})
	for i := 0; i < 2; i++ {
		st.AddMessagePiece(ctx, newPiece(a1.ID, "one"))
	}
	st.AddMessagePiece(ctx, newPiece(b1.ID, "other"))
	got, err := st.MessagePieceCounts(ctx, "alice")
	if err != nil || len(got) != 1 || got[a1.ID] != 2 || got[a2.ID] != 0 {
		t.Errorf("alice: %v %v", got, err)
	}
	if got, _ := st.MessagePieceCounts(ctx, "bob"); len(got) != 1 || got[b1.ID] != 1 {
		t.Errorf("bob: %v", got)
	}
}
