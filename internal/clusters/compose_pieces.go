package clusters

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/compose"
	"koncierge/internal/store"
)

// The photos of a draft: what a screen showed, frozen when it was taken. The server checks every cluster the photo names against what
// the author may see, notes the author's role on each, and remakes the link from an allowlist: it never keeps what the address of a
// screen carries beyond that (the filters of the messages above all).

func registerComposePieces(s *api.Server, h *handlers) {
	s.Handle("POST /api/v1/messages/drafts/{draft}/pieces", api.Reader, h.msgPiecePost)
	s.Handle("PUT /api/v1/messages/drafts/{draft}/pieces/{piece}", api.Reader, h.msgPiecePut)
	s.Handle("DELETE /api/v1/messages/drafts/{draft}/pieces/{piece}", api.Reader, h.msgPieceDelete)
	s.Handle("GET /api/v1/messages/drafts/{draft}/pieces/{piece}/image", api.Reader, h.msgPieceImage)
}

// pieceOut is a photo of a draft as its author is given it.
type pieceOut struct {
	ID       int64      `json:"id"`
	Pos      int        `json:"pos"`
	Kept     bool       `json:"kept"`
	Kind     string     `json:"kind"`
	Clusters []string   `json:"clusters"`
	Roles    []string   `json:"roles,omitempty"`
	Object   string     `json:"object"`
	At       int64      `json:"at"`
	Title    string     `json:"title"`
	Note     string     `json:"note"`
	Lines    []string   `json:"lines"`
	Bars     []pieceBar `json:"bars"`
	Link     string     `json:"link"`
	HasImage bool       `json:"hasImage"`
	Masked   bool       `json:"masked,omitempty"`
}

type pieceBar = compose.Bar

type pieceFacts struct {
	Lines []string   `json:"lines"`
	Bars  []pieceBar `json:"bars"`
}

func pieceView(p store.MessagePiece) pieceOut {
	out := pieceOut{ID: p.ID, Pos: p.Pos, Kept: p.Kept, Kind: p.Kind, Clusters: []string{}, Object: p.Object, At: p.At, Title: p.Title, Note: p.Note,
		Lines: []string{}, Bars: []pieceBar{}, Link: p.Link, HasImage: p.HasImage}
	json.Unmarshal([]byte(p.Clusters), &out.Clusters)
	var f pieceFacts
	if json.Unmarshal([]byte(p.Facts), &f) == nil {
		if f.Lines != nil {
			out.Lines = f.Lines
		}
		if f.Bars != nil {
			out.Bars = f.Bars
		}
	}
	return out
}

// msgDraftPieces gives the photos of a draft.
func (h *handlers) msgDraftPieces(r *http.Request, d store.MessageDraft) ([]pieceOut, error) {
	all, err := h.s.Store().MessagePieces(r.Context(), d.ID)
	if err != nil {
		return nil, err
	}
	out := make([]pieceOut, 0, len(all))
	for _, p := range all {
		out = append(out, h.pieceFor(r, p))
	}
	return out, nil
}

// pieceLinkQuery is the allowlist of the address of a screen: the date, the window and the tab. A screen of messages keeps none.
var pieceLinkQuery = []string{"at", "win", "tab"}

// pieceRoutes are the screens a link may lead to, as the router of the web gives them; the first group of a route of a cluster is the
// cluster. The screen of messages keeps no parameter: its address carries what was looked for.
var pieceRoutes = []*regexp.Regexp{
	regexp.MustCompile(`^/$`),
	regexp.MustCompile(`^/(?:settings|audit|koncierge/health|koncierge/rights)/?$`),
	regexp.MustCompile(`^/c/([^/]+)(?:/(?:rack/[^/]+|m/[^/]+|b/\d+|flow|org|t/[^/]+|g/[^/]+(?:/t/[^/]+)?|journal|events|compare|alerts|moves|operations|replays|approvals|security|schemas|connect(?:/[^/]+/[^/]+)?|versions|spread|checks|cleanup|streams(?:/[^/]+)?))?/?$`),
}
var pieceMessagesRoute = regexp.MustCompile(`^/c/([^/]+)/messages/?$`)

// pieceAlertsRoute is the one screen whose address keeps one more parameter: `a`, the number of the alert, an integer only.
var pieceAlertsRoute = regexp.MustCompile(`^/c/[^/]+/alerts/?$`)

// pieceChecksRoute keeps one more parameter as well: `control`, the check that is open, a word of small letters only.
var pieceChecksRoute = regexp.MustCompile(`^/c/[^/]+/checks/?$`)
var pieceControlName = regexp.MustCompile(`^[a-z_]{1,40}$`)

func isNumber(v string) bool {
	if v == "" || len(v) > 18 {
		return false
	}
	for _, c := range v {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// remakeLink gives the link of a photo remade: a path of a screen whose cluster is one of the photo, and of its query only what the
// allowlist keeps (nothing on the screen of messages).
func remakeLink(link string, clusters []string) (string, error) {
	if link == "" {
		return "", nil
	}
	bad := api.BadRequest("link: not the address of a screen of the clusters of the photo")
	u, err := url.Parse(link)
	if err != nil {
		return "", bad
	}
	path := u.EscapedPath()
	var m []string
	messages := false
	if m = pieceMessagesRoute.FindStringSubmatch(path); m != nil {
		messages = true
	}
	for i := 0; m == nil && i < len(pieceRoutes); i++ {
		m = pieceRoutes[i].FindStringSubmatch(path)
	}
	if m == nil {
		return "", bad
	}
	if len(m) > 1 {
		id, err := url.PathUnescape(m[1])
		if err != nil || !slices.Contains(clusters, id) {
			return "", bad
		}
	}
	q := url.Values{}
	if !messages {
		for _, k := range pieceLinkQuery {
			if v := u.Query().Get(k); v != "" && len(v) <= 64 && !strings.ContainsAny(v, "<>\"'`\\ ") {
				q.Set(k, v)
			}
		}
	}
	if v := u.Query().Get("a"); pieceAlertsRoute.MatchString(path) && isNumber(v) {
		q.Set("a", v)
	}
	// The page of the health is of no cluster: its address names the one that is read.
	if v := u.Query().Get("cluster"); path == "/koncierge/health" && slices.Contains(clusters, v) {
		q.Set("cluster", v)
	}
	if v := u.Query().Get("control"); pieceChecksRoute.MatchString(path) && pieceControlName.MatchString(v) {
		q.Set("control", v)
	}
	out := path
	if len(q) > 0 {
		out += "?" + q.Encode()
	}
	return out, nil
}

// showsMessages says whether a remade link leads to the content of messages: their screen, or their tab of a topic.
func showsMessages(link string) bool {
	u, err := url.Parse(link)
	return err == nil && (pieceMessagesRoute.MatchString(u.EscapedPath()) || u.Query().Get("tab") == "messages")
}

// roleWord is the spelling of a role in a photo.
func roleWord(r auth.Role) string { return auth.RoleName(r) }

type piecePostBody struct {
	compose.Piece
	Image []byte `json:"image"`
}

func (h *handlers) msgPiecePost(w http.ResponseWriter, r *http.Request) {
	d, ok := h.msgDraftWritable(w, r)
	if !ok {
		return
	}
	var b piecePostBody
	if err := api.DecodeJSONMax(r, &b, 2<<20); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	p, err := b.Piece.Clean()
	if err != nil {
		h.s.Fail(w, r, api.BadRequest(err.Error()))
		return
	}
	// A photo of a view carries the name of the screen, its object, its date and its link: no line, no bar, no image.
	if p.Kind == compose.KindView && (len(p.Lines) > 0 || len(p.Bars) > 0 || len(b.Image) > 0) {
		h.s.Fail(w, r, api.BadRequest("a photo of a view has no line, no bar and no image"))
		return
	}
	// A photo of a screen is its verdict and figures in lines: nothing drawn.
	if p.Kind == compose.KindScreen && (len(p.Bars) > 0 || len(b.Image) > 0) {
		h.s.Fail(w, r, api.BadRequest("a photo of a screen has no bar and no image"))
		return
	}
	// The photo of the fleet names every cluster the author sees now, and nothing else: its role on each is noted like any other photo's.
	if p.Kind == compose.KindFleet {
		if p.Object != "" {
			h.s.Fail(w, r, api.BadRequest("a photo of the fleet has no object"))
			return
		}
		p.Clusters = nil
		for _, c := range h.reg.List() {
			if h.visible(r, c.Cfg.ID) {
				p.Clusters = append(p.Clusters, c.Cfg.ID)
			}
		}
	}
	// Every cluster of the photo is one that the author sees: told as unknown otherwise. Its role is noted for later.
	roles := map[string]string{}
	for _, c := range p.Clusters {
		if !h.visible(r, c) {
			h.s.Fail(w, r, api.NotFound("unknown cluster"))
			return
		}
		roles[c] = roleWord(h.s.User(r).RoleOn(c))
	}
	if !h.objectOfFirst(p) {
		h.s.Fail(w, r, api.NotFound("unknown object"))
		return
	}
	if p.Link, err = remakeLink(p.Link, p.Clusters); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// Its lines must never come from a screen that shows messages.
	if p.Kind == compose.KindScreen && showsMessages(p.Link) {
		h.s.Fail(w, r, api.BadRequest("a photo of a screen is not taken of a screen of messages"))
		return
	}
	var image []byte
	if len(b.Image) > 0 {
		if image, err = compose.CleanImage(b.Image); err != nil {
			h.s.Fail(w, r, api.BadRequest("image: "+err.Error()))
			return
		}
	}
	clusters, _ := json.Marshal(p.Clusters)
	if p.Clusters == nil {
		clusters = []byte("[]")
	}
	rolesJSON, _ := json.Marshal(roles)
	facts, _ := json.Marshal(pieceFacts{Lines: p.Lines, Bars: p.Bars})
	got, err := h.s.Store().AddMessagePiece(r.Context(), store.MessagePiece{Draft: d.ID, Kind: p.Kind, Clusters: string(clusters), Roles: string(rolesJSON),
		Object: p.Object, At: p.At, Title: p.Title, Facts: string(facts), Link: p.Link, Image: image})
	switch {
	case errors.Is(err, store.ErrAlreadySent):
		h.s.Fail(w, r, errAlreadySent)
	case errors.Is(err, store.ErrNotFound):
		h.s.Fail(w, r, api.NotFound("unknown draft"))
	case errors.Is(err, store.ErrTooMany):
		h.s.Fail(w, r, api.Error(http.StatusConflict, "too_many_pieces", "a draft keeps "+strconv.Itoa(store.MaxMessagePieces)+" photos at most"))
	case errors.Is(err, store.ErrTooLong):
		h.s.Fail(w, r, api.Error(http.StatusRequestEntityTooLarge, "too_large", "the photos of a draft weigh 4 MiB at most"))
	case err != nil:
		h.s.Fail(w, r, err)
	default:
		api.WriteJSON(w, http.StatusCreated, pieceView(got))
	}
}

func roleRank(word string) int {
	switch word {
	case "operator":
		return 2
	case "reader":
		return 1
	}
	return 0
}

// pieceMasked says whether the author's role on a cluster of the photo is now lower than when it was taken (a cluster it no longer sees
// included): the photo can hold what a reader does not see, so it is held back.
func (h *handlers) pieceMasked(r *http.Request, p store.MessagePiece) bool {
	var roles map[string]string
	if json.Unmarshal([]byte(p.Roles), &roles) != nil {
		return true
	}
	for c, was := range roles {
		// A cluster the author no longer sees (gone from the configuration included: the role of the account alone would then be the global one) masks it.
		if !h.visible(r, c) || roleRank(roleWord(h.s.User(r).RoleOn(c))) < roleRank(was) {
			return true
		}
	}
	return false
}

// pieceFor gives a photo to its author: only its place, its tick and the clusters of it that the author still sees (never a hidden one:
// the screen says "taken as operator of X") when its role became a lesser one.
func (h *handlers) pieceFor(r *http.Request, p store.MessagePiece) pieceOut {
	if h.pieceMasked(r, p) {
		seen := []string{}
		var all []string
		json.Unmarshal([]byte(p.Clusters), &all)
		for _, c := range all {
			if h.visible(r, c) {
				seen = append(seen, c)
			}
		}
		return pieceOut{ID: p.ID, Pos: p.Pos, Kept: p.Kept, Kind: p.Kind, Clusters: seen, Lines: []string{}, Bars: []pieceBar{}, Masked: true}
	}
	return pieceView(p)
}

// msgPieceOf gives the photo of the path when it is on a draft of the caller.
func (h *handlers) msgPieceOf(w http.ResponseWriter, r *http.Request, write bool) (store.MessagePiece, bool) {
	own := h.msgDraftOf
	if write {
		own = h.msgDraftWritable
	}
	d, ok := own(w, r)
	if !ok {
		return store.MessagePiece{}, false
	}
	id, err := strconv.ParseInt(r.PathValue("piece"), 10, 64)
	if err == nil {
		var p store.MessagePiece
		if p, err = h.s.Store().MessagePiece(r.Context(), id); err == nil && p.Draft == d.ID {
			return p, true
		} else if err == nil {
			err = store.ErrNotFound
		}
	}
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, strconv.ErrSyntax) || errors.Is(err, strconv.ErrRange) {
		h.s.Fail(w, r, api.NotFound("unknown photo"))
	} else {
		h.s.Fail(w, r, err)
	}
	return store.MessagePiece{}, false
}

func (h *handlers) pieceMaskedError(w http.ResponseWriter, r *http.Request) {
	h.s.Fail(w, r, api.Error(http.StatusForbidden, "masked", "your role on a cluster of this photo is lower than when it was taken"))
}

// msgPiecePut ticks or unticks a photo and changes its note.
func (h *handlers) msgPiecePut(w http.ResponseWriter, r *http.Request) {
	p, ok := h.msgPieceOf(w, r, true)
	if !ok {
		return
	}
	var b struct {
		Kept *bool   `json:"kept"`
		Note *string `json:"note"`
	}
	if err := api.DecodeJSON(r, &b); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if h.pieceMasked(r, p) {
		h.pieceMaskedError(w, r)
		return
	}
	if b.Note != nil {
		n, err := compose.Note(*b.Note)
		if err != nil {
			h.s.Fail(w, r, api.BadRequest(err.Error()))
			return
		}
		b.Note = &n
	}
	got, err := h.s.Store().SetMessagePiece(r.Context(), p.ID, b.Kept, b.Note)
	switch {
	case errors.Is(err, store.ErrAlreadySent):
		h.s.Fail(w, r, errAlreadySent)
	case errors.Is(err, store.ErrNotFound):
		h.s.Fail(w, r, api.NotFound("unknown photo"))
	case errors.Is(err, store.ErrTooLong):
		h.s.Fail(w, r, api.Error(http.StatusRequestEntityTooLarge, "too_large", "the photos of a draft weigh 4 MiB at most"))
	case err != nil:
		h.s.Fail(w, r, err)
	default:
		api.WriteJSON(w, http.StatusOK, h.pieceFor(r, got))
	}
}

// msgPieceDelete erases a photo, a masked one too: the author may always clear it.
func (h *handlers) msgPieceDelete(w http.ResponseWriter, r *http.Request) {
	p, ok := h.msgPieceOf(w, r, true)
	if !ok {
		return
	}
	switch err := h.s.Store().DeleteMessagePiece(r.Context(), p.ID); {
	case errors.Is(err, store.ErrAlreadySent):
		h.s.Fail(w, r, errAlreadySent)
	case errors.Is(err, store.ErrNotFound):
		h.s.Fail(w, r, api.NotFound("unknown photo"))
	case err != nil:
		h.s.Fail(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// msgPieceImage gives the image of a photo; none for a masked one.
func (h *handlers) msgPieceImage(w http.ResponseWriter, r *http.Request) {
	p, ok := h.msgPieceOf(w, r, false)
	if !ok {
		return
	}
	if h.pieceMasked(r, p) {
		h.pieceMaskedError(w, r)
		return
	}
	img, err := h.s.Store().MessagePieceImage(r.Context(), p.ID)
	if err != nil || len(img) == 0 {
		h.s.Fail(w, r, api.NotFound("this photo has no image"))
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write(img)
}

// objectOfFirst says whether the object a photo names belongs to the first cluster of the photo, when the last reading of that cluster
// knows it: a group, a topic or a broker (its id) that is not in the reading is refused. Without a reading, with an incomplete list of
// groups, or for another kind of photo, nothing is read from the cluster and the photo goes.
func (h *handlers) objectOfFirst(p compose.Piece) bool {
	if p.Object == "" || len(p.Clusters) == 0 {
		return true
	}
	c, ok := h.reg.Get(p.Clusters[0])
	if !ok || c.coll == nil {
		return true
	}
	t := c.coll.Latest().Topology
	if t == nil {
		return true
	}
	switch p.Kind {
	case compose.KindTopic:
		return t.Topic(p.Object) != nil
	case compose.KindGroup:
		return t.GroupsIncomplete || t.Group(p.Object) != nil
	case compose.KindBroker:
		id, err := strconv.ParseInt(p.Object, 10, 32)
		if err != nil {
			return true
		}
		for _, b := range t.Brokers {
			if int64(b.ID) == id {
				return true
			}
		}
		return false
	}
	return true
}
