package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

// notesRig is the rig of the roles with two teams: alice operates a and reads b,
// bob reads b and d, carol operates c.
func notesRig(t *testing.T) *rolesRig {
	t.Helper()
	r := newRolesRig(t)
	r.reg.SetTeams([]config.Team{{Name: "payments"}, {Name: "logistics"}})
	return r
}

func noteIn(t *testing.T, body string) store.Note {
	t.Helper()
	var n store.Note
	if err := json.Unmarshal([]byte(body), &n); err != nil {
		t.Fatalf("a note: %v in %s", err, body)
	}
	return n
}

// add writes a note as p and expects it to be created.
func (p *person) addNote(body map[string]any) store.Note {
	p.r.t.Helper()
	status, out := p.do("POST", "/api/v1/notes", body)
	if status != 201 {
		p.r.t.Fatalf("POST note %v: %d %s", body, status, out)
	}
	return noteIn(p.r.t, out)
}

func notePath(id int64) string { return fmt.Sprintf("/api/v1/notes/%d", id) }

// noteTitles lists the titles that p reads with the query.
func (p *person) noteTitles(query string) []string {
	p.r.t.Helper()
	status, out := p.do("GET", "/api/v1/notes"+query, nil)
	if status != 200 {
		p.r.t.Fatalf("GET notes%s: %d %s", query, status, out)
	}
	var page struct {
		Total int
		Items []map[string]any
	}
	if err := json.Unmarshal([]byte(out), &page); err != nil {
		p.r.t.Fatal(err)
	}
	titles := []string{}
	for _, it := range page.Items {
		if _, has := it["body"]; has {
			p.r.t.Errorf("a list carries no text: %v", it)
		}
		titles = append(titles, it["title"].(string))
	}
	slices.Sort(titles)
	if page.Total != len(titles) {
		p.r.t.Errorf("total %d for %v", page.Total, titles)
	}
	return titles
}

func TestNotesCreateReadUpdateDelete(t *testing.T) {
	r := notesRig(t)
	alice := r.must("alice", ldaptest.AlicePassword)
	created := alice.addNote(map[string]any{
		"title": "  Astreinte  ", "keywords": []string{"On-Call", " contacts ", "on-call", ""}, "body": "# Contacts\n<b>x</b>\n",
	})
	if created.ID == 0 || created.Title != "Astreinte" || !slices.Equal(created.Keywords, []string{"on-call", "contacts"}) ||
		created.Body != "# Contacts\n<b>x</b>\n" || created.Cluster != "" || created.Team != "" || created.Author != "alice" ||
		created.Created != t0.UnixMilli() || created.Updated != created.Created {
		t.Fatalf("created: %+v", created)
	}
	// The text is returned as written.
	status, out := alice.do("GET", notePath(created.ID), nil)
	if got := noteIn(t, out); status != 200 || got.Body != created.Body || got.Title != "Astreinte" {
		t.Fatalf("read: %d %s", status, out)
	}
	if got := alice.noteTitles(""); !slices.Equal(got, []string{"Astreinte"}) {
		t.Errorf("list: %v", got)
	}

	// Another operator rewrites it, for a team now: the creation date stays, the author is the last one.
	carol := r.must("carol", ldaptest.CarolPassword)
	status, out = carol.do("PUT", notePath(created.ID), map[string]any{"title": "Astreinte payments", "keywords": []string{"pay"}, "body": "v2", "team": "payments"})
	saved := noteIn(t, out)
	if status != 200 || saved.Team != "payments" || saved.Body != "v2" || saved.Author != "carol" || saved.Created != created.Created || saved.Updated < created.Updated {
		t.Fatalf("update: %d %s", status, out)
	}
	if status, out = alice.do("GET", notePath(created.ID), nil); status != 200 || noteIn(t, out).Team != "payments" {
		t.Errorf("read after update: %d %s", status, out)
	}

	if status, out = alice.do("DELETE", notePath(created.ID), map[string]any{}); status != 204 {
		t.Fatalf("delete: %d %s", status, out)
	}
	for _, method := range []string{"GET", "PUT", "DELETE"} {
		if status, out = alice.do(method, notePath(created.ID), map[string]any{"title": "x"}); status != 404 || !strings.Contains(out, "unknown note") {
			t.Errorf("%s a deleted note: %d %s", method, status, out)
		}
	}
	if status, _ = alice.do("GET", "/api/v1/notes/abc", nil); status != 400 {
		t.Errorf("a note that is not a number: %d", status)
	}
}

func TestNotesRefuseWhatIsMalformed(t *testing.T) {
	r := notesRig(t)
	alice := r.must("alice", ldaptest.AlicePassword)
	many := make([]string, 21)
	for i := range many {
		many[i] = fmt.Sprintf("k%d", i)
	}
	for name, body := range map[string]map[string]any{
		"no title":         {"title": "  "},
		"a title on lines": {"title": "a\nb"},
		"a long title":     {"title": strings.Repeat("é", 201)},
		"a long keyword":   {"title": "t", "keywords": []string{strings.Repeat("k", 33)}},
		"a comma":          {"title": "t", "keywords": []string{"a,b"}},
		"too many words":   {"title": "t", "keywords": many},
		"cluster and team": {"title": "t", "cluster": "a", "team": "payments"},
		"unknown team":     {"title": "t", "team": "nobody"},
		"NUL":              {"title": "t", "body": "a\x00b"},
		"unknown field":    {"title": "t", "color": "red"},
	} {
		if status, out := alice.do("POST", "/api/v1/notes", body); status != 400 {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	if len(alice.noteTitles("")) != 0 {
		t.Errorf("nothing was kept: %v", alice.noteTitles(""))
	}
	// 20 keywords are fine.
	alice.addNote(map[string]any{"title": "t", "keywords": many[:20]})
}

func TestNoteTextIsBoundedTo16KiB(t *testing.T) {
	r := notesRig(t)
	alice := r.must("alice", ldaptest.AlicePassword)
	full := strings.Repeat("é", 8192) // 16384 bytes
	n := alice.addNote(map[string]any{"title": "full", "body": full})
	if len(n.Body) != 16384 {
		t.Fatalf("kept %d bytes", len(n.Body))
	}
	for name, body := range map[string]string{"a byte more": full + "a", "ASCII": strings.Repeat("a", 16385)} {
		if status, out := alice.do("POST", "/api/v1/notes", map[string]any{"title": "big", "body": body}); status != 413 || !strings.Contains(out, "too_large") {
			t.Errorf("%s: %d %s", name, status, out)
		}
		if status, out := alice.do("PUT", notePath(n.ID), map[string]any{"title": "big", "body": body}); status != 413 {
			t.Errorf("update, %s: %d %s", name, status, out)
		}
	}
	if status, out := alice.do("GET", notePath(n.ID), nil); status != 200 || noteIn(t, out).Body != full {
		t.Errorf("the note is untouched: %d", status)
	}
}

func TestNotesSearchAndFilters(t *testing.T) {
	r := notesRig(t)
	alice := r.must("alice", ldaptest.AlicePassword)
	alice.addNote(map[string]any{"title": "Retard du groupe billing", "keywords": []string{"lag"}, "body": "Prévenir l'astreinte", "team": "payments"})
	alice.addNote(map[string]any{"title": "Fenêtre de maintenance", "keywords": []string{"Maintenance"}, "body": "le samedi", "cluster": "a"})
	alice.addNote(map[string]any{"title": "Contacts", "keywords": []string{"astreinte"}, "body": "Hugo, Claire"})
	for q, want := range map[string][]string{
		"":                           {"Contacts", "Fenêtre de maintenance", "Retard du groupe billing"},
		"?q=billing":                 {"Retard du groupe billing"},
		"?q=BILLING":                 {"Retard du groupe billing"},
		"?q=lag":                     {"Retard du groupe billing"},
		"?q=astreinte":               {"Contacts", "Retard du groupe billing"}, // a keyword and a text
		"?q=astreinte+hugo":          {"Contacts"},
		"?q=FEN%C3%8ATRE":            {"Fenêtre de maintenance"},
		"?q=samedi+maintenance":      {"Fenêtre de maintenance"},
		"?q=nothing":                 {},
		"?cluster=a":                 {"Fenêtre de maintenance"},
		"?team=payments":             {"Retard du groupe billing"},
		"?general=true":              {"Contacts"},
		"?general=true&q=billing":    {},
		"?cluster=a&q=astreinte":     {},
		"?team=payments&q=astreinte": {"Retard du groupe billing"},
	} {
		if got := alice.noteTitles(q); !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", q, got, want)
		}
	}
	// A page.
	status, out := alice.do("GET", "/api/v1/notes?limit=1&offset=2", nil)
	var page struct{ Total, Offset int }
	json.Unmarshal([]byte(out), &page)
	if status != 200 || page.Total != 3 || page.Offset != 2 {
		t.Errorf("page: %d %s", status, out)
	}
	// A cluster that the caller has no role on is told as unknown.
	if status, _ := alice.do("GET", "/api/v1/notes?cluster=c", nil); status != 404 {
		t.Errorf("cluster c: %d", status)
	}
}

// A note about a cluster is for whoever has a role there; a general note or one about
// a team is for everybody.
func TestANoteAboutAClusterIsSeenByWhoHasARoleThere(t *testing.T) {
	r := notesRig(t)
	ctx := context.Background()
	alice, bob, carol := r.must("alice", ldaptest.AlicePassword), r.must("bob", ldaptest.BobPassword), r.must("carol", ldaptest.CarolPassword)
	general := alice.addNote(map[string]any{"title": "general"})
	team := alice.addNote(map[string]any{"title": "team", "team": "logistics"})
	onA := alice.addNote(map[string]any{"title": "on a", "cluster": "a"})
	onC := carol.addNote(map[string]any{"title": "on c", "cluster": "c"})
	onB, err := r.st.AddNote(ctx, store.Note{Title: "on b", Cluster: "b", Author: "x"})
	if err != nil {
		t.Fatal(err)
	}
	for who, want := range map[*person][]string{
		alice: {"general", "on a", "on b", "team"}, // operates a, reads b
		bob:   {"general", "on b", "team"},         // reads b and d
		carol: {"general", "on c", "team"},
	} {
		if got := who.noteTitles(""); !slices.Equal(got, want) {
			t.Errorf("list: %v, want %v", got, want)
		}
	}
	read := func(p *person, n store.Note) int {
		status, _ := p.do("GET", notePath(n.ID), nil)
		return status
	}
	for _, c := range []struct {
		who  *person
		note store.Note
		want int
	}{
		{alice, general, 200}, {bob, general, 200}, {carol, team, 200},
		{alice, onA, 200}, {bob, onA, 404}, {carol, onA, 404},
		{alice, onB, 200}, {bob, onB, 200}, {carol, onB, 404},
		{alice, onC, 404}, {carol, onC, 200},
	} {
		if got := read(c.who, c.note); got != c.want {
			t.Errorf("read note %q: %d, want %d", c.note.Title, got, c.want)
		}
	}
	// The filter by cluster of one that is hidden answers as for a cluster that is not there.
	if status, _ := bob.do("GET", "/api/v1/notes?cluster=a", nil); status != 404 {
		t.Errorf("bob filters on a: %d", status)
	}
	if got := bob.noteTitles("?q=on"); !slices.Equal(got, []string{"on b"}) {
		t.Errorf("a search does not find what is hidden: %v", got)
	}
}

func TestWhoMayWriteNotes(t *testing.T) {
	r := notesRig(t)
	ctx := context.Background()
	alice, bob, carol := r.must("alice", ldaptest.AlicePassword), r.must("bob", ldaptest.BobPassword), r.must("carol", ldaptest.CarolPassword)
	general := alice.addNote(map[string]any{"title": "general"})
	onA := alice.addNote(map[string]any{"title": "on a", "cluster": "a"})
	onB, err := r.st.AddNote(ctx, store.Note{Title: "on b", Cluster: "b", Author: "x"})
	if err != nil {
		t.Fatal(err)
	}
	body := func(extra map[string]any) map[string]any {
		b := map[string]any{"title": "changed"}
		for k, v := range extra {
			b[k] = v
		}
		return b
	}
	type call struct {
		name   string
		who    *person
		method string
		path   string
		body   map[string]any
		want   int
	}
	for _, c := range []call{
		// A reader writes nothing, anywhere.
		{"reader creates", bob, "POST", "/api/v1/notes", body(nil), 403},
		{"reader updates a general note", bob, "PUT", notePath(general.ID), body(nil), 403},
		{"reader deletes a general note", bob, "DELETE", notePath(general.ID), map[string]any{}, 403},
		{"reader updates a note of a cluster", bob, "PUT", notePath(onB.ID), body(nil), 403},
		// An operator of one cluster writes the general notes and those of the teams.
		{"general by the operator of a", alice, "POST", "/api/v1/notes", body(nil), 201},
		{"general by the operator of c", carol, "PUT", notePath(general.ID), body(nil), 200},
		{"team by the operator of a", alice, "POST", "/api/v1/notes", body(map[string]any{"team": "payments"}), 201},
		// A note of a cluster, by the operators of that cluster only.
		{"on a, by its operator", alice, "PUT", notePath(onA.ID), body(map[string]any{"cluster": "a"}), 200},
		{"on a, by one who reads b", alice, "POST", "/api/v1/notes", body(map[string]any{"cluster": "b"}), 403},
		{"on b, update by one who reads it", alice, "PUT", notePath(onB.ID), body(map[string]any{"cluster": "b"}), 403},
		{"on b, moved to a by one who reads b", alice, "PUT", notePath(onB.ID), body(map[string]any{"cluster": "a"}), 403},
		{"on b, deleted by one who reads b", alice, "DELETE", notePath(onB.ID), map[string]any{}, 403},
		{"on a, moved to b", alice, "PUT", notePath(onA.ID), body(map[string]any{"cluster": "b"}), 403},
		{"on a, taken by another operator", carol, "PUT", notePath(onA.ID), body(nil), 404},
		{"on a, deleted by another operator", carol, "DELETE", notePath(onA.ID), map[string]any{}, 404},
		{"on a, moved to c by another operator", carol, "PUT", notePath(onA.ID), body(map[string]any{"cluster": "c"}), 404},
		{"on c, created by one who has no role there", alice, "POST", "/api/v1/notes", body(map[string]any{"cluster": "c"}), 404},
		{"on a general note, moved to c", alice, "PUT", notePath(general.ID), body(map[string]any{"cluster": "c"}), 404},
		{"on a general note, moved to a", alice, "PUT", notePath(general.ID), body(map[string]any{"cluster": "a"}), 200},
		{"on a, back to general", alice, "PUT", notePath(general.ID), body(nil), 200},
	} {
		if status, out := c.who.do(c.method, c.path, c.body); status != c.want {
			t.Errorf("%s: %d %s, want %d", c.name, status, out, c.want)
		}
	}
	// What was refused changed nothing.
	if n, err := r.st.Note(ctx, onB.ID); err != nil || n.Title != "on b" || n.Cluster != "b" {
		t.Errorf("note of b: %+v %v", n, err)
	}
	if n, err := r.st.Note(ctx, onA.ID); err != nil || n.Cluster != "a" || n.Title != "changed" || n.Author != "alice" {
		t.Errorf("note of a: %+v %v", n, err)
	}
}

// Each write leaves its entry, with its author, the title and what the note is about,
// not its text; the entry of a note of a cluster is under that cluster.
func TestNotesAreInTheJournal(t *testing.T) {
	r := notesRig(t)
	ctx := context.Background()
	alice, carol := r.must("alice", ldaptest.AlicePassword), r.must("carol", ldaptest.CarolPassword)
	g := alice.addNote(map[string]any{"title": "general", "body": "SECRET TEXT"})
	c := alice.addNote(map[string]any{"title": "on a", "cluster": "a", "body": "SECRET TEXT"})
	if status, out := carol.do("PUT", notePath(g.ID), map[string]any{"title": "general v2", "team": "payments", "body": "SECRET TEXT 2"}); status != 200 {
		t.Fatal(status, out)
	}
	if status, out := alice.do("DELETE", notePath(c.ID), map[string]any{}); status != 204 {
		t.Fatal(status, out)
	}
	// Refused: nothing is written.
	if status, _ := alice.do("PUT", notePath(c.ID), map[string]any{"title": "gone"}); status != 404 {
		t.Fatal(status)
	}
	entries, err := r.st.AuditsIn(ctx, store.AuditScope{}, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		if strings.HasPrefix(e.Action, "note.") {
			got = append(got, fmt.Sprintf("%s %s %s %s", e.Action, e.Actor, e.Target, e.Details))
			if strings.Contains(string(e.Details), "SECRET") {
				t.Errorf("the text is in the journal: %s", e.Details)
			}
		}
	}
	slices.Reverse(got) // oldest first
	want := []string{
		fmt.Sprintf(`note.create alice note/%d {"title":"general"}`, g.ID),
		fmt.Sprintf(`note.create alice a/note/%d {"cluster":"a","title":"on a"}`, c.ID),
		fmt.Sprintf(`note.update carol note/%d {"team":"payments","title":"general v2","was":{"title":"general"}}`, g.ID),
		fmt.Sprintf(`note.delete alice a/note/%d {"cluster":"a","title":"on a"}`, c.ID),
	}
	if !slices.Equal(got, want) {
		t.Errorf("journal:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// The operators of c do not read the entries of a.
	others, err := r.st.AuditsIn(ctx, store.AuditScope{Only: []string{"c/"}}, 50, 0)
	if err != nil || len(others) != 0 {
		t.Errorf("entries under c: %v %v", others, err)
	}
}

// A note that leaves a cluster leaves nothing of it readable by whoever has no role there: the
// entry that says what it was, its title and its cluster, is under that cluster; the one under
// its new place says what it is now. An operator of the clusters with no role on a reads only
// the second.
func TestANoteMovedOutOfAClusterIsNotToldToWhoHasNoRoleThere(t *testing.T) {
	r := notesRig(t)
	ctx := context.Background()
	alice := r.must("alice", ldaptest.AlicePassword)
	n := alice.addNote(map[string]any{"title": "SECRET OF A", "cluster": "a"})
	if status, out := alice.do("PUT", notePath(n.ID), map[string]any{"title": "now general"}); status != 200 {
		t.Fatal(status, out)
	}
	// And back under a cluster, which tells nothing of what it was to those who read the general ones.
	if status, out := alice.do("PUT", notePath(n.ID), map[string]any{"title": "SECRET AGAIN", "cluster": "a"}); status != 200 {
		t.Fatal(status, out)
	}
	list := func(sc store.AuditScope) []string {
		entries, err := r.st.AuditsIn(ctx, sc, 50, 0)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range entries {
			if strings.HasPrefix(e.Action, "note.") {
				got = append(got, fmt.Sprintf("%s %s %s", e.Action, e.Target, e.Details))
			}
		}
		slices.Reverse(got)
		return got
	}
	blind := list(store.AuditScope{Except: []string{"a/"}})
	want := []string{
		fmt.Sprintf(`note.update note/%d {"title":"now general"}`, n.ID),
		fmt.Sprintf(`note.update note/%d {"moved":true,"title":"now general"}`, n.ID),
	}
	if !slices.Equal(blind, want) {
		t.Errorf("without a role on a:\n%s\nwant:\n%s", strings.Join(blind, "\n"), strings.Join(want, "\n"))
	}
	for _, line := range blind {
		if strings.Contains(line, "SECRET") || strings.Contains(line, `"a"`) {
			t.Errorf("a cluster is told to who has no role there: %s", line)
		}
	}
	// The operators of a read the whole story under a.
	mine := list(store.AuditScope{Only: []string{"a/"}})
	want = []string{
		fmt.Sprintf(`note.create a/note/%d {"cluster":"a","title":"SECRET OF A"}`, n.ID),
		fmt.Sprintf(`note.update a/note/%d {"cluster":"a","moved":true,"title":"SECRET OF A"}`, n.ID),
		fmt.Sprintf(`note.update a/note/%d {"cluster":"a","title":"SECRET AGAIN"}`, n.ID),
	}
	if !slices.Equal(mine, want) {
		t.Errorf("under a:\n%s\nwant:\n%s", strings.Join(mine, "\n"), strings.Join(want, "\n"))
	}
}

// A note about a cluster that the configuration no longer has (removed, or renamed) is read and
// changed by nobody, whatever their global role, until the cluster is back: the role on a
// cluster that is not there is not the global one, and no list says it exists.
func TestANoteOfAClusterGoneFromTheConfigurationIsForNobody(t *testing.T) {
	r := notesRig(t)
	ctx := context.Background()
	alice, bob := r.must("alice", ldaptest.AlicePassword), r.must("bob", ldaptest.BobPassword)
	gone, err := r.st.AddNote(ctx, store.Note{Title: "of rh", Cluster: "rh", Author: "x"})
	if err != nil {
		t.Fatal(err)
	}
	general := alice.addNote(map[string]any{"title": "general"})
	for name, who := range map[string]*person{"alice": alice, "bob": bob} {
		if got := who.noteTitles(""); !slices.Equal(got, []string{"general"}) {
			t.Errorf("%s lists %v", name, got)
		}
		if got := who.noteTitles("?q=rh"); len(got) != 0 {
			t.Errorf("%s searches %v", name, got)
		}
		if status, _ := who.do("GET", "/api/v1/notes?cluster=rh", nil); status != 404 {
			t.Errorf("%s filters on rh: %d", name, status)
		}
		if status, _ := who.do("GET", notePath(gone.ID), nil); status != 404 {
			t.Errorf("%s reads: %d", name, status)
		}
	}
	for _, c := range []struct {
		name, method, path string
		body               map[string]any
	}{
		{"update", "PUT", notePath(gone.ID), map[string]any{"title": "mine now"}},
		{"update to a", "PUT", notePath(gone.ID), map[string]any{"title": "mine now", "cluster": "a"}},
		{"delete", "DELETE", notePath(gone.ID), map[string]any{}},
		{"create", "POST", "/api/v1/notes", map[string]any{"title": "x", "cluster": "rh"}},
		{"move a note to it", "PUT", notePath(general.ID), map[string]any{"title": "x", "cluster": "rh"}},
	} {
		if status, out := alice.do(c.method, c.path, c.body); status != 404 {
			t.Errorf("%s: %d %s", c.name, status, out)
		}
	}
	if n, err := r.st.Note(ctx, gone.ID); err != nil || n.Title != "of rh" || n.Cluster != "rh" {
		t.Errorf("the note changed: %+v %v", n, err)
	}
}
