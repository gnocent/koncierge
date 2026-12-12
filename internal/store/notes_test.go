package store

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
)

func TestNotes(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	if _, err := st.Note(ctx, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no note yet: %v", err)
	}
	a, err := st.AddNote(ctx, Note{Title: "Astreinte", Keywords: []string{"on-call"}, Body: "# Contacts", Author: "alice"})
	if err != nil || a.ID == 0 || a.Created != t0.UnixMilli() || a.Updated != a.Created {
		t.Fatalf("added: %+v %v", a, err)
	}
	clk.Advance(time.Hour)
	b, _ := st.AddNote(ctx, Note{Title: "Maintenance", Cluster: "prod", Author: "bob"})
	c, _ := st.AddNote(ctx, Note{Title: "Billing", Team: "payments", Author: "bob"})

	got, err := st.Note(ctx, a.ID)
	if err != nil || got.Title != "Astreinte" || !slices.Equal(got.Keywords, []string{"on-call"}) || got.Body != "# Contacts" {
		t.Errorf("read: %+v %v", got, err)
	}
	if got, _ := st.Note(ctx, b.ID); got.Keywords == nil || len(got.Keywords) != 0 {
		t.Errorf("no keywords is an empty list: %#v", got.Keywords)
	}

	titles := func(f NoteFilter) []string {
		t.Helper()
		list, err := st.Notes(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, n := range list {
			out = append(out, n.Title)
		}
		return out
	}
	for name, c := range map[string]struct {
		f    NoteFilter
		want []string
	}{
		"all, the latest saved first": {NoteFilter{}, []string{"Billing", "Maintenance", "Astreinte"}},
		"a cluster":                   {NoteFilter{Cluster: "prod"}, []string{"Maintenance"}},
		"another cluster":             {NoteFilter{Cluster: "dev"}, []string{}},
		"a team":                      {NoteFilter{Team: "payments"}, []string{"Billing"}},
		"general":                     {NoteFilter{General: true}, []string{"Astreinte"}},
	} {
		if got := titles(c.f); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}

	// Updating stamps it, keeps the creation date and says who saved last.
	clk.Advance(time.Hour)
	up, err := st.UpdateNote(ctx, Note{ID: a.ID, Title: "Astreinte v2", Team: "payments", Author: "carol"})
	if err != nil || up.Title != "Astreinte v2" || up.Team != "payments" || up.Author != "carol" || up.Body != "" ||
		up.Created != t0.UnixMilli() || up.Updated != t0.Add(2*time.Hour).UnixMilli() {
		t.Errorf("updated: %+v %v", up, err)
	}
	if got := titles(NoteFilter{}); got[0] != "Astreinte v2" {
		t.Errorf("the one saved last is first: %v", got)
	}
	if _, err := st.UpdateNote(ctx, Note{ID: 999, Title: "x", Author: "carol"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("update of an unknown note: %v", err)
	}

	if err := st.DeleteNote(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteNote(ctx, c.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete twice: %v", err)
	}
	if got := titles(NoteFilter{}); len(got) != 2 {
		t.Errorf("after the delete: %v", got)
	}
	// A note is about a cluster or a team, not both: the table says so too.
	if _, err := st.AddNote(ctx, Note{Title: "both", Cluster: "a", Team: "t", Author: "x"}); err == nil {
		t.Error("a note about a cluster and a team was kept")
	}
}

func TestNoteMatches(t *testing.T) {
	n := Note{Title: "Retard du groupe billing", Keywords: []string{"Lag", "astreinte"}, Body: "Prévenir l'ÉQUIPE\nvite"}
	for q, want := range map[string]bool{
		"": true, "   ": true, "billing": true, "BILLING": true, "lag": true, "astreinte": true, "équipe": true, "vite": true,
		"billing vite": true, "billing nothing": false, "nothing": false, "du groupe": true,
	} {
		if got := n.Matches(q); got != want {
			t.Errorf("Matches(%q) = %v", q, got)
		}
	}
	// A word does not straddle the fields.
	if (Note{Title: "ab", Keywords: []string{"cd"}}).Matches("abcd") {
		t.Error("abcd found across the title and a keyword")
	}
}

// A database of before the notes opens, and has none.
func TestNotesTableComesWithTheMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "meta.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	notes := slices.IndexFunc(metaSchema, func(step string) bool { return strings.Contains(step, "CREATE TABLE org_note") })
	if notes < 0 {
		t.Fatal("no migration creates org_note: the ones before are not touched, a migration is added at the end")
	}
	if err := Migrate(ctx, db, metaSchema[:notes]); err != nil {
		t.Fatal(err)
	}
	db.Close()
	st, err := Open(ctx, dir, clock.NewManual(t0))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if list, err := st.Notes(ctx, NoteFilter{}); err != nil || len(list) != 0 {
		t.Errorf("notes of an older database: %v %v", list, err)
	}
}
