package clusters

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"koncierge/internal/api"
	"koncierge/internal/compose"
	"koncierge/internal/store"
)

// The drafts of the composed message are private to their author: a draft of another account is told as one that does not exist. The
// routes carry the text a person wrote and the photos a screen took; never the content of a Kafka message.

const (
	maxDraftChannels = 20
	maxChannelName   = 100
	maxDraftAbout    = 20
	maxSubject       = compose.MaxTitle
	maxTemplate      = 32
)

// registerCompose adds the routes of the composed message.
func registerCompose(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/messages/drafts", api.Reader, h.msgDraftsList)
	s.Handle("POST /api/v1/messages/drafts", api.Reader, h.msgDraftsPost)
	s.Handle("GET /api/v1/messages/drafts/{draft}", api.Reader, h.msgDraftGet)
	registerComposePieces(s, h)
	registerComposePreview(s, h)
	registerComposeExport(s, h)
	registerComposeSend(s, h)
	registerComposeSent(s, h)
	registerComposeOutgoing(s, h)
	s.Handle("PUT /api/v1/messages/drafts/{draft}", api.Reader, h.msgDraftPut)
	s.Handle("DELETE /api/v1/messages/drafts/{draft}", api.Reader, h.msgDraftDelete)
}

// msgDraftAbout is an alert a draft is about.
type msgDraftAbout struct {
	Cluster string `json:"cluster"`
	Episode int64  `json:"episode"`
}

// msgDraftOut is a draft as its author is given it.
type msgDraftOut struct {
	ID       int64           `json:"id"`
	Lang     string          `json:"lang"`
	Template string          `json:"template"`
	Subject  string          `json:"subject"`
	Body     string          `json:"body"`
	Channels []string        `json:"channels"`
	About    []msgDraftAbout `json:"about"`
	TZ       int             `json:"tz"`
	Zone     string          `json:"zone"`
	Rev      int64           `json:"rev"`
	Created  int64           `json:"created"`
	Updated  int64           `json:"updated"`
	// SentMs and SentID: when the draft was sent (or may have been) and the line of the log; absent while it was not.
	SentMs int64 `json:"sent_ms,omitempty"`
	SentID int64 `json:"sent_id,omitempty"`
	// SentState is the state of that line: sending, sent or unknown.
	SentState string `json:"sent_state,omitempty"`
	// NPieces is the number of photos the draft keeps, masked ones included.
	NPieces int        `json:"n_pieces"`
	Pieces  []pieceOut `json:"pieces,omitempty"`
}

// msgDraftSeen is the draft as its author reads it. A line still sending whose token has ended (the relay answered, the end of the line
// could not be written) is ended by what the token says first, so the draft is not locked, nor said in hand, until the next start.
func (h *handlers) msgDraftSeen(r *http.Request, d store.MessageDraft) store.MessageDraft {
	if d.SentState != "sending" || h.reg.msgStore == nil {
		return d
	}
	l, err := h.s.Store().MessageSent(r.Context(), d.SentID)
	if err != nil || !h.reg.settleFromToken(r.Context(), l.ID, l.Audit, l.Recipients) {
		return d
	}
	if n, err := h.s.Store().MessageDraft(r.Context(), d.ID); err == nil {
		return n
	}
	return d
}

// msgDraftViewFor is the view of a draft for the caller: the alerts it is about on a cluster the caller does not see (any more) are not named.
func (h *handlers) msgDraftViewFor(r *http.Request, d store.MessageDraft) msgDraftOut {
	out := msgDraftView(h.msgDraftSeen(r, d))
	seen := make([]msgDraftAbout, 0, len(out.About))
	for _, a := range out.About {
		if h.visible(r, a.Cluster) {
			seen = append(seen, a)
		}
	}
	out.About = seen
	return out
}

func msgDraftView(d store.MessageDraft) msgDraftOut {
	out := msgDraftOut{ID: d.ID, Lang: d.Lang, Template: d.Template, Subject: d.Subject, Body: d.Body, Channels: []string{}, About: []msgDraftAbout{}, TZ: d.TZ, Zone: d.Zone, Rev: d.Rev, Created: d.Created, Updated: d.Updated, SentMs: d.SentMs, SentID: d.SentID, SentState: d.SentState}
	if d.Channels != "" {
		json.Unmarshal([]byte(d.Channels), &out.Channels)
	}
	if d.About != "" {
		json.Unmarshal([]byte(d.About), &out.About)
	}
	return out
}

// msgDraftBody is what a person sends to start a draft or to change one; an absent field is kept (a new draft has it empty). Rev is
// the revision the change is made on (PUT).
type msgDraftBody struct {
	Lang     *string          `json:"lang"`
	Template *string          `json:"template"`
	Subject  *string          `json:"subject"`
	Body     *string          `json:"body"`
	Channels *[]string        `json:"channels"`
	About    *[]msgDraftAbout `json:"about"`
	TZ       *int             `json:"tz"`
	Zone     *string          `json:"zone"`
	Rev      int64            `json:"rev"`
}

// apply puts the fields sent over the draft, cleaned and checked; an alert it is about must be on a cluster the caller sees.
func (h *handlers) msgApplyDraftBody(r *http.Request, b msgDraftBody, d store.MessageDraft) (store.MessageDraft, error) {
	if b.Lang != nil {
		if *b.Lang != "fr" && *b.Lang != "en" {
			return d, api.BadRequest("lang is fr or en")
		}
		d.Lang = *b.Lang
	}
	if b.TZ != nil {
		if *b.TZ < -12*60 || *b.TZ > 14*60 {
			return d, api.BadRequest("tz is the offset of your screen from UTC in minutes, from -720 to 840")
		}
		d.TZ = *b.TZ
		d.Zone = "" // a client that sends only the offset has the offset read, not a zone it did not mean
	}
	if b.Zone != nil {
		if *b.Zone != "" {
			if _, err := time.LoadLocation(*b.Zone); err != nil || *b.Zone == "Local" {
				return d, api.BadRequest("zone is not a name of the IANA base of zones")
			}
		}
		d.Zone = *b.Zone
	}
	if b.Template != nil {
		t := compose.Text(*b.Template, false)
		if utf8.RuneCountInString(t) > maxTemplate {
			return d, api.BadRequest("template is a short word")
		}
		d.Template = t
	}
	if b.Subject != nil {
		t := compose.Text(*b.Subject, false)
		if utf8.RuneCountInString(t) > maxSubject {
			return d, api.BadRequest("subject is " + strconv.Itoa(maxSubject) + " characters at most")
		}
		d.Subject = t
	}
	if b.Body != nil {
		t, err := compose.Note(*b.Body)
		if err != nil {
			return d, api.BadRequest("body is " + strconv.Itoa(compose.MaxNote) + " characters at most")
		}
		d.Body = t
	}
	if b.Channels != nil {
		list := []string{}
		for _, c := range *b.Channels {
			c = compose.Text(c, false)
			if c == "" || utf8.RuneCountInString(c) > maxChannelName {
				return d, api.BadRequest("a channel has a name of " + strconv.Itoa(maxChannelName) + " characters at most")
			}
			list = append(list, c)
		}
		if len(list) > maxDraftChannels {
			return d, api.BadRequest("at most " + strconv.Itoa(maxDraftChannels) + " channels")
		}
		raw, _ := json.Marshal(list)
		d.Channels = string(raw)
	}
	if b.About != nil {
		if len(*b.About) > maxDraftAbout {
			return d, api.BadRequest("at most " + strconv.Itoa(maxDraftAbout) + " alerts")
		}
		for _, a := range *b.About {
			if !h.visible(r, a.Cluster) || a.Episode <= 0 {
				return d, api.BadRequest("about: an alert of a cluster you see")
			}
		}
		raw, _ := json.Marshal(*b.About)
		d.About = string(raw)
	}
	return d, nil
}

// msgDraftOf gives the draft of the path when the caller wrote it; any other is told as one that does not exist.
func (h *handlers) msgDraftOf(w http.ResponseWriter, r *http.Request) (store.MessageDraft, bool) {
	id, err := strconv.ParseInt(r.PathValue("draft"), 10, 64)
	if err == nil {
		var d store.MessageDraft
		if d, err = h.s.Store().MessageDraft(r.Context(), id); err == nil && d.Author == h.s.User(r).Name {
			return d, true
		} else if err == nil {
			err = store.ErrNotFound
		}
	}
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, strconv.ErrSyntax) || errors.Is(err, strconv.ErrRange) {
		h.s.Fail(w, r, api.NotFound("unknown draft"))
	} else {
		h.s.Fail(w, r, err)
	}
	return store.MessageDraft{}, false
}

func (h *handlers) msgDraftsList(w http.ResponseWriter, r *http.Request) {
	all, err := h.s.Store().MessageDrafts(r.Context(), h.s.User(r).Name)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	counts, err := h.s.Store().MessagePieceCounts(r.Context(), h.s.User(r).Name)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	items := make([]msgDraftOut, 0, len(all))
	for _, d := range all {
		v := h.msgDraftViewFor(r, d)
		v.NPieces = counts[d.ID]
		items = append(items, v)
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *handlers) msgDraftsPost(w http.ResponseWriter, r *http.Request) {
	var b msgDraftBody
	if err := api.DecodeJSON(r, &b); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	d, err := h.msgApplyDraftBody(r, b, store.MessageDraft{Author: h.s.User(r).Name, Lang: "en"})
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	d, err = h.s.Store().AddMessageDraft(r.Context(), d)
	switch {
	case errors.Is(err, store.ErrTooMany):
		h.s.Fail(w, r, api.Error(http.StatusConflict, "too_many_drafts", "an account keeps "+strconv.Itoa(store.MaxMessageDrafts)+" drafts at most"))
	case errors.Is(err, store.ErrTooLong):
		h.s.Fail(w, r, api.Error(http.StatusRequestEntityTooLarge, "too_large", "the draft is too long"))
	case err != nil:
		h.s.Fail(w, r, err)
	default:
		api.WriteJSON(w, http.StatusCreated, h.msgDraftViewFor(r, d))
	}
}

func (h *handlers) msgDraftGet(w http.ResponseWriter, r *http.Request) {
	d, ok := h.msgDraftOf(w, r)
	if !ok {
		return
	}
	out := h.msgDraftViewFor(r, d)
	var err error
	if out.Pieces, err = h.msgDraftPieces(r, d); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	out.NPieces = len(out.Pieces)
	api.WriteJSON(w, http.StatusOK, out)
}

// msgDraftWritable is msgDraftOf for a write: a draft that went, or may have gone (sending, sent, unknown), is read only, as for the send.
func (h *handlers) msgDraftWritable(w http.ResponseWriter, r *http.Request) (store.MessageDraft, bool) {
	d, ok := h.msgDraftOf(w, r)
	if ok && d.SentState != "" {
		h.s.Fail(w, r, errAlreadySent)
		return d, false
	}
	return d, ok
}

// msgDraftPut changes the fields sent, on the revision the caller read (409 `stale` when it moved on); the reading of the preview is
// forgotten by the store.
func (h *handlers) msgDraftPut(w http.ResponseWriter, r *http.Request) {
	d, ok := h.msgDraftWritable(w, r)
	if !ok {
		return
	}
	var b msgDraftBody
	if err := api.DecodeJSON(r, &b); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if b.Rev <= 0 {
		h.s.Fail(w, r, api.BadRequest("rev is the revision the change is made on"))
		return
	}
	n, err := h.msgApplyDraftBody(r, b, d)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	n, err = h.s.Store().UpdateMessageDraft(r.Context(), d.ID, b.Rev, n)
	switch {
	case errors.Is(err, store.ErrStale):
		h.s.Fail(w, r, api.Error(http.StatusConflict, "stale", "the draft was changed since you read it"))
	case errors.Is(err, store.ErrAlreadySent):
		h.s.Fail(w, r, errAlreadySent)
	case errors.Is(err, store.ErrNotFound):
		h.s.Fail(w, r, api.NotFound("unknown draft"))
	case errors.Is(err, store.ErrTooLong):
		h.s.Fail(w, r, api.Error(http.StatusRequestEntityTooLarge, "too_large", "the draft is too long"))
	case err != nil:
		h.s.Fail(w, r, err)
	default:
		out := h.msgDraftViewFor(r, n)
		if out.Pieces, err = h.msgDraftPieces(r, n); err != nil {
			h.s.Fail(w, r, err)
			return
		}
		out.NPieces = len(out.Pieces)
		api.WriteJSON(w, http.StatusOK, out)
	}
}

// msgDraftDelete erases a draft of the caller with its photos.
func (h *handlers) msgDraftDelete(w http.ResponseWriter, r *http.Request) {
	d, ok := h.msgDraftOf(w, r)
	if !ok {
		return
	}
	switch err := h.s.Store().DeleteMessageDraft(r.Context(), d.ID); {
	case errors.Is(err, store.ErrNotFound):
		h.s.Fail(w, r, api.NotFound("unknown draft"))
	case err != nil:
		h.s.Fail(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
