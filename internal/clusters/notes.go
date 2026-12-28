package clusters

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// The notes are what people of the organisation write down in Koncierge: a title,
// keywords and a text in Markdown, about a team, a cluster or neither. The text is
// kept as written and never turned into HTML here; whoever reads it (the screen,
// the assistant) takes it for data. A note about a cluster is read by whoever has a
// role on that cluster and written by its operators; a general note or one about a
// team is read by everybody and written by whoever operates at least one cluster.

// Bounds of a note.
const (
	maxNoteBody     = 16 << 10 // bytes, UTF-8
	maxNoteTitle    = 200      // characters
	maxNoteKeywords = 20
	maxNoteKeyword  = 32 // characters
)

func registerNotes(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/notes", api.Reader, h.notes)
	s.Handle("GET /api/v1/notes/{note}", api.Reader, h.note)
	s.Handle("GET /api/v1/clusters/{id}/notes/board", api.Reader, h.noteBoard)
	s.Handle("GET /api/v1/clusters/{id}/notes/about", api.Reader, h.noteAbout)
	s.Handle("POST /api/v1/notes", api.OperatorAnywhere, h.noteAdd)
	s.Handle("PUT /api/v1/notes/{note}", api.OperatorAnywhere, h.notePut)
	s.Handle("DELETE /api/v1/notes/{note}", api.OperatorAnywhere, h.noteDelete)
}

// noteItem is a note in a list: everything but its text.
type noteItem struct {
	ID       int64    `json:"id"`
	Title    string   `json:"title"`
	Keywords []string `json:"keywords"`
	Cluster  string   `json:"cluster,omitempty"`
	Team     string   `json:"team,omitempty"`
	Author   string   `json:"author"`
	Created  int64    `json:"created"`
	Updated  int64    `json:"updated"`
}

// noteSeen says whether the caller may read the note: one about a cluster is for
// whoever has a role on it, any other for everybody. A cluster that the configuration
// no longer has (removed, or renamed) has no role: RoleOn would answer with the global
// one, so its notes are for nobody until it is back.
func (h *handlers) noteSeen(me auth.User, n store.Note) bool {
	if n.Cluster == "" {
		return true
	}
	_, there := h.reg.Get(n.Cluster)
	return there && me.RoleOn(n.Cluster) != auth.RoleNone
}

// notes lists the notes that the caller may read, the latest saved first. q keeps
// those where every word is in the title, the keywords or the text; cluster, team
// and general=true keep those about that cluster, that team, or neither.
func (h *handlers) notes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.NoteFilter{Cluster: q.Get("cluster"), Team: q.Get("team"), General: api.BoolParam(r, "general", false)}
	if f.Cluster != "" && !h.visible(r, f.Cluster) {
		h.s.Fail(w, r, api.NotFound("unknown cluster"))
		return
	}
	all, err := h.s.Store().Notes(r.Context(), f)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	me, text := h.s.User(r), q.Get("q")
	items := []noteItem{}
	for _, n := range all {
		if h.noteSeen(me, n) && n.Matches(text) {
			items = append(items, noteItem{n.ID, n.Title, n.Keywords, n.Cluster, n.Team, n.Author, n.Created, n.Updated})
		}
	}
	page, err := api.Paginate(r, items)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, page)
}

// noteOf reads the note named by the path. One that the caller may not read is
// as good as gone.
func (h *handlers) noteOf(w http.ResponseWriter, r *http.Request) (store.Note, bool) {
	id, err := strconv.ParseInt(r.PathValue("note"), 10, 64)
	if err != nil {
		h.s.Fail(w, r, api.BadRequest("a note is a number"))
		return store.Note{}, false
	}
	n, err := h.s.Store().Note(r.Context(), id)
	if err == nil && !h.noteSeen(h.s.User(r), n) {
		err = store.ErrNotFound
	}
	if errors.Is(err, store.ErrNotFound) {
		err = api.NotFound("unknown note")
	}
	if err != nil {
		h.s.Fail(w, r, err)
		return store.Note{}, false
	}
	return n, true
}

func (h *handlers) note(w http.ResponseWriter, r *http.Request) {
	if n, ok := h.noteOf(w, r); ok {
		api.WriteJSON(w, http.StatusOK, n)
	}
}

// noteBody is what a person sends to write a note.
type noteBody struct {
	Title    string   `json:"title"`
	Keywords []string `json:"keywords"`
	Body     string   `json:"body"`
	Cluster  string   `json:"cluster"`
	Team     string   `json:"team"`
}

// cleanNote checks what is sent and returns the note it makes (without author or
// dates), or the error to answer: 400, and 413 for a text over 16 KiB.
func (h *handlers) cleanNote(b noteBody) (store.Note, error) {
	plain := func(s string) bool { return utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl) }
	title := strings.TrimSpace(b.Title)
	switch {
	case title == "":
		return store.Note{}, api.BadRequest("a note has a title")
	case utf8.RuneCountInString(title) > maxNoteTitle || !plain(title):
		return store.Note{}, api.BadRequest("a title is one line of " + strconv.Itoa(maxNoteTitle) + " characters at most")
	}
	keywords := []string{}
	for _, k := range b.Keywords {
		if k = strings.ToLower(strings.TrimSpace(k)); k == "" || slices.Contains(keywords, k) {
			continue
		}
		if utf8.RuneCountInString(k) > maxNoteKeyword || !plain(k) || strings.Contains(k, ",") {
			return store.Note{}, api.BadRequest("a keyword is " + strconv.Itoa(maxNoteKeyword) + " characters at most, on one line, without a comma")
		}
		keywords = append(keywords, k)
	}
	if len(keywords) > maxNoteKeywords {
		return store.Note{}, api.BadRequest("a note has " + strconv.Itoa(maxNoteKeywords) + " keywords at most")
	}
	if len(b.Body) > maxNoteBody {
		return store.Note{}, api.Error(http.StatusRequestEntityTooLarge, "too_large", "the text of a note is "+strconv.Itoa(maxNoteBody)+" bytes at most")
	}
	if !utf8.ValidString(b.Body) || strings.ContainsRune(b.Body, 0) {
		return store.Note{}, api.BadRequest("the text of a note is UTF-8 without NUL")
	}
	if b.Cluster != "" && b.Team != "" {
		return store.Note{}, api.BadRequest("a note is about a cluster or about a team, not both")
	}
	if b.Team != "" && !slices.Contains(h.reg.teamsNow().Names(), b.Team) {
		return store.Note{}, api.BadRequest("unknown team")
	}
	return store.Note{Title: title, Keywords: keywords, Body: b.Body, Cluster: b.Cluster, Team: b.Team}, nil
}

// mayWriteAbout checks that the caller may write a note about a cluster (empty:
// none, which the route has already let in): it sees the cluster, 404 otherwise,
// and operates it, 403 otherwise.
func (h *handlers) mayWriteAbout(w http.ResponseWriter, r *http.Request, cluster string) bool {
	if cluster == "" {
		return true
	}
	if !h.visible(r, cluster) {
		h.s.Fail(w, r, api.NotFound("unknown cluster"))
		return false
	}
	return h.operates(w, r, cluster)
}

// mayWriteNote checks that the caller may change a note that exists: it sees it
// (noteOf: the note of a cluster that is not in the configuration is seen by nobody),
// and operates its cluster, 403 otherwise.
func (h *handlers) mayWriteNote(w http.ResponseWriter, r *http.Request, n store.Note) bool {
	return n.Cluster == "" || h.operates(w, r, n.Cluster)
}

// noteTarget is what the journal says a note is about: the cluster first, as the
// entries of a cluster are, so that it is kept from whoever has no role on it.
func noteTarget(n store.Note) string {
	id := "note/" + strconv.FormatInt(n.ID, 10)
	if n.Cluster != "" {
		return n.Cluster + "/" + id
	}
	return id
}

// noteDetails is what the journal keeps of a note: its title and what it is
// about, not its text.
func noteDetails(n store.Note) map[string]any {
	d := map[string]any{"title": n.Title}
	if n.Cluster != "" {
		d["cluster"] = n.Cluster
	}
	if n.Team != "" {
		d["team"] = n.Team
	}
	return d
}

func (h *handlers) noteAdd(w http.ResponseWriter, r *http.Request) {
	var body noteBody
	if err := api.DecodeJSON(r, &body); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	n, err := h.cleanNote(body)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if !h.mayWriteAbout(w, r, n.Cluster) {
		return
	}
	n.Author = h.s.User(r).Name
	n, err = h.s.Store().AddNote(r.Context(), n)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	h.s.Audit(r, "note.create", noteTarget(n), noteDetails(n))
	api.WriteJSON(w, http.StatusCreated, n)
}

// notePut replaces a note. The caller must be able to write about where the note
// is now and about where it goes: a note cannot be moved out of a cluster whose
// operator one is not, nor into one.
func (h *handlers) notePut(w http.ResponseWriter, r *http.Request) {
	var body noteBody
	if err := api.DecodeJSON(r, &body); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	was, ok := h.noteOf(w, r)
	if !ok || !h.mayWriteNote(w, r, was) {
		return
	}
	n, err := h.cleanNote(body)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if !h.mayWriteAbout(w, r, n.Cluster) {
		return
	}
	n.ID, n.Author = was.ID, h.s.User(r).Name
	n, err = h.s.Store().UpdateNote(r.Context(), n)
	if errors.Is(err, store.ErrNotFound) {
		err = api.NotFound("unknown note")
	}
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if was.Cluster == n.Cluster {
		details := noteDetails(n)
		details["was"] = noteDetails(was)
		h.s.Audit(r, "note.update", noteTarget(n), details)
	} else {
		// A note that changes cluster has two entries, each under the cluster it tells of and
		// telling only of it: what it was under its old one, what it is under the new one. One
		// entry under the new cluster would show the old cluster and its title to those who
		// have no role on the old one.
		left := noteDetails(was)
		left["moved"] = true
		h.s.Audit(r, "note.update", noteTarget(was), left)
		h.s.Audit(r, "note.update", noteTarget(n), noteDetails(n))
	}
	api.WriteJSON(w, http.StatusOK, n)
}

func (h *handlers) noteDelete(w http.ResponseWriter, r *http.Request) {
	n, ok := h.noteOf(w, r)
	if !ok || !h.mayWriteNote(w, r, n) {
		return
	}
	if err := h.s.Store().DeleteNote(r.Context(), n.ID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			err = api.NotFound("unknown note")
		}
		h.s.Fail(w, r, err)
		return
	}
	h.s.Audit(r, "note.delete", noteTarget(n), noteDetails(n))
	w.WriteHeader(http.StatusNoContent)
}
