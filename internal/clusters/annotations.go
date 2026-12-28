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
	"koncierge/internal/store"
)

// An annotation is what a person knows about a cluster and Koncierge cannot see: a remark, or a change made by hand or by
// another tool. It is always about a cluster, and about one object of it (or the team, or the cluster itself). It is read by
// whoever has a role on the cluster and written by its operators. The text is plain text, kept as written and never turned
// into Markdown or HTML.

// Bounds of an annotation.
const (
	maxAnnotationText = 500 // characters
	maxAnnotationRef  = 64  // characters
	maxAnnotationName = 249 // characters, the length of a topic name
)

// annotationBody is what a person sends to write an annotation. Updated is the stamp read, for a change (409 when somebody
// saved since).
type annotationBody struct {
	Nature  string `json:"nature"`
	Scope   string `json:"scope"`
	Name    string `json:"name"`
	From    int64  `json:"from"`
	To      int64  `json:"to"`
	Text    string `json:"text"`
	Ref     string `json:"ref"`
	Updated int64  `json:"updated"`
}

// cleanAnnotation checks what is sent and returns the annotation it makes (without cluster, author or stamps), or the 400 to
// answer. teams are the names of the teams.
func cleanAnnotation(b annotationBody, teams []string) (store.Annotation, error) {
	plain := func(s string) bool { return utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl) }
	a := store.Annotation{Nature: b.Nature, Scope: b.Scope, Name: strings.TrimSpace(b.Name), From: b.From, To: b.To,
		Text: strings.TrimSpace(b.Text), Ref: strings.TrimSpace(b.Ref)}
	if a.Nature != store.AnnotationNote && a.Nature != store.AnnotationChange {
		return a, api.BadRequest("nature is note or change")
	}
	name := a.Name
	switch a.Scope {
	case "cluster":
		if name != "" {
			return a, api.BadRequest("an annotation of the cluster has no name")
		}
	case "broker":
		if n, err := strconv.Atoi(name); err != nil || n < 0 || strconv.Itoa(n) != name {
			return a, api.BadRequest("a broker is a number")
		}
	case "topic", "group":
		if name == "" || utf8.RuneCountInString(name) > maxAnnotationName || !plain(name) {
			return a, api.BadRequest("name the " + a.Scope + " (" + strconv.Itoa(maxAnnotationName) + " characters at most, on one line)")
		}
	case "team":
		if !slices.Contains(teams, name) {
			return a, api.BadRequest("unknown team")
		}
	default:
		return a, api.BadRequest("scope is cluster, broker, topic, group or team")
	}
	if a.From <= 0 || a.To < 0 || (a.To != 0 && a.To < a.From) {
		return a, api.BadRequest("a date, and an end that is not before it (or none)")
	}
	switch n := utf8.RuneCountInString(a.Text); {
	case n == 0:
		return a, api.BadRequest("an annotation has a text")
	case n > maxAnnotationText:
		return a, api.BadRequest("the text of an annotation is " + strconv.Itoa(maxAnnotationText) + " characters at most")
	case !utf8.ValidString(a.Text) || strings.ContainsFunc(strings.NewReplacer("\n", "", "\r", "", "\t", "").Replace(a.Text), unicode.IsControl):
		return a, api.BadRequest("the text of an annotation is plain text")
	}
	if utf8.RuneCountInString(a.Ref) > maxAnnotationRef || !plain(a.Ref) {
		return a, api.BadRequest("a reference is one line of " + strconv.Itoa(maxAnnotationRef) + " characters at most")
	}
	return a, nil
}

// annotationTarget is what the journal says an annotation is about: the cluster first, as the entries of a cluster are.
func annotationTarget(cluster string, id int64) string {
	return cluster + "/annotation/" + strconv.FormatInt(id, 10)
}

// annotationDetails is what the journal keeps of an annotation: what it is about, never its text.
func annotationDetails(a store.Annotation) map[string]any {
	d := map[string]any{"nature": a.Nature, "scope": a.Scope}
	if a.Name != "" {
		d["name"] = a.Name
	}
	return d
}

// annotations lists those of the cluster that touch the window, the oldest first.
func (h *handlers) annotations(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.visible(r, id) {
		h.s.Fail(w, r, api.NotFound("unknown cluster"))
		return
	}
	from, to, ok := h.window(w, r, 7*24*3600*1000)
	if !ok {
		return
	}
	items, err := h.s.Store().Annotations(r.Context(), id, from, to)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *handlers) annotationAdd(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body annotationBody
	if err := api.DecodeJSON(r, &body); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if !h.visible(r, id) {
		h.s.Fail(w, r, api.NotFound("unknown cluster"))
		return
	}
	a, err := cleanAnnotation(body, h.reg.teamsNow().Names())
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	a.Cluster, a.Author = id, h.s.User(r).Name
	a, err = h.s.Store().AddAnnotation(r.Context(), a)
	h.reg.chronicleMem.forget(id) // the chronicles of the cluster are read again with the note
	h.reg.lanesMem.forget(id)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	h.s.Audit(r, "annotation.create", annotationTarget(id, a.ID), annotationDetails(a))
	api.WriteJSON(w, http.StatusCreated, a)
}

// annotationOf reads the annotation named by the path, of the cluster named by the path: one of another cluster is as good as gone.
func (h *handlers) annotationOf(w http.ResponseWriter, r *http.Request) (store.Annotation, bool) {
	n, err := strconv.ParseInt(r.PathValue("annotation"), 10, 64)
	if err != nil {
		h.s.Fail(w, r, api.BadRequest("an annotation is a number"))
		return store.Annotation{}, false
	}
	a, err := h.s.Store().Annotation(r.Context(), n)
	if err == nil && (a.Cluster != r.PathValue("id") || !h.visible(r, a.Cluster)) {
		err = store.ErrNotFound
	}
	if errors.Is(err, store.ErrNotFound) {
		err = api.NotFound("unknown annotation")
	}
	if err != nil {
		h.s.Fail(w, r, err)
		return a, false
	}
	return a, true
}

// annotationGet reads one annotation by its number, with the rights of the list: 404 when it is gone.
func (h *handlers) annotationGet(w http.ResponseWriter, r *http.Request) {
	if a, ok := h.annotationOf(w, r); ok {
		api.WriteJSON(w, http.StatusOK, a)
	}
}

func (h *handlers) annotationPut(w http.ResponseWriter, r *http.Request) {
	var body annotationBody
	if err := api.DecodeJSON(r, &body); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	was, ok := h.annotationOf(w, r)
	if !ok {
		return
	}
	a, err := cleanAnnotation(body, teamsKeeping(h.reg.teamsNow().Names(), was))
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	a.ID, a.Cluster, a.Author, a.Updated = was.ID, was.Cluster, h.s.User(r).Name, body.Updated
	a, err = h.s.Store().UpdateAnnotation(r.Context(), a)
	h.reg.chronicleMem.forget(was.Cluster)
	h.reg.lanesMem.forget(was.Cluster)
	switch {
	case errors.Is(err, store.ErrConflict):
		if now, gerr := h.s.Store().Annotation(r.Context(), was.ID); gerr == nil { // who saved it, when, and what it is now
			api.WriteJSON(w, http.StatusConflict, map[string]any{"error": "the annotation was saved by " + now.Author + " since you read it", "code": "conflict", "by": now.Author, "at": now.Updated, "current": now})
			return
		}
		err = api.Error(http.StatusConflict, "conflict", "the annotation was saved by somebody else since you read it")
	case errors.Is(err, store.ErrNotFound):
		err = api.NotFound("unknown annotation")
	}
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	details := annotationDetails(a)
	details["was"] = annotationDetails(was)
	h.s.Audit(r, "annotation.update", annotationTarget(a.Cluster, a.ID), details)
	api.WriteJSON(w, http.StatusOK, a)
}

func (h *handlers) annotationDelete(w http.ResponseWriter, r *http.Request) {
	a, ok := h.annotationOf(w, r)
	if !ok {
		return
	}
	delErr := h.s.Store().DeleteAnnotation(r.Context(), a.ID)
	h.reg.chronicleMem.forget(a.Cluster)
	h.reg.lanesMem.forget(a.Cluster)
	if err := delErr; err != nil {
		if errors.Is(err, store.ErrNotFound) {
			err = api.NotFound("unknown annotation")
		}
		h.s.Fail(w, r, err)
		return
	}
	h.s.Audit(r, "annotation.delete", annotationTarget(a.Cluster, a.ID), annotationDetails(a))
	w.WriteHeader(http.StatusNoContent)
}

// teamsKeeping are the teams that an annotation may name when it is corrected: the team it already names stays accepted
// even when the team is gone, so that its text can still be corrected.
func teamsKeeping(teams []string, was store.Annotation) []string {
	if was.Scope == "team" && !slices.Contains(teams, was.Name) {
		return append(slices.Clone(teams), was.Name)
	}
	return teams
}
