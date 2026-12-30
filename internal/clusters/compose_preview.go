package clusters

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/compose"
	"koncierge/internal/store"
)

// The preview of a composed message: the channels of the draft are resolved into addresses as they are now, the sheet and the text are
// made, and the reading is kept on the draft (the hash of a token and the print of what was shown). The send recomposes, compares the
// print and consumes the token. A photo the author may no longer see (its role became a lesser one) is left out of every sheet.

func registerComposePreview(s *api.Server, h *handlers) {
	s.Handle("POST /api/v1/messages/drafts/{draft}/preview", api.Reader, h.msgPreview)
	s.Handle("PUT /api/v1/messages/drafts/{draft}/pieces/order", api.Reader, h.msgPiecesOrder)
}

// sheet is what a draft makes of itself for its author, before any address.
type sheet struct {
	msg      compose.Message
	text     string
	html     string   // for the mail (images by cid:): what the print is made of
	view     string   // the same sheet with its images in the page, for the export
	preview  string   // the same again with no link to follow, for the frame of the screen (the text of a link is kept)
	clusters []string // the clusters the included photos and the alerts name, sorted
	pieces   int
	excluded int // photos held back for a lesser role
	images   [][32]byte
	titles   []sentPiece
}

// sentPiece is what the journal keeps of a photo: no image, no fact.
type sentPiece struct {
	Title    string   `json:"title"`
	Object   string   `json:"object"`
	At       int64    `json:"at"`
	Clusters []string `json:"clusters"`
}

// sheetOf makes the message of a draft: the photos ticked and not masked, in their order.
func (h *handlers) sheetOf(r *http.Request, d store.MessageDraft) (sheet, error) {
	var sh sheet
	all, err := h.s.Store().MessagePieces(r.Context(), d.ID)
	if err != nil {
		return sh, err
	}
	seen := map[string]bool{}
	loc := time.FixedZone("", d.TZ*60)
	if d.Zone != "" { // the zone by its name gives a summer date its own offset; a draft of before has the offset of its day
		if l, err := time.LoadLocation(d.Zone); err == nil {
			loc = l
		}
	}
	m := compose.Message{Lang: d.Lang, Subject: d.Subject, Body: d.Body, Author: d.Author, Loc: loc}
	if h.reg.alerts != nil {
		m.BaseURL = h.reg.alerts.PublicURL()
	}
	for _, p := range all {
		if !p.Kept {
			continue
		}
		if h.pieceMasked(r, p) {
			sh.excluded++
			continue
		}
		out := pieceView(p)
		var image []byte
		if p.HasImage {
			if image, err = h.s.Store().MessagePieceImage(r.Context(), p.ID); err != nil {
				return sh, err
			}
			sh.images = append(sh.images, sha256.Sum256(image))
		}
		m.Items = append(m.Items, compose.Item{Piece: compose.Piece{Kind: out.Kind, Clusters: out.Clusters, Object: out.Object, At: out.At, Title: out.Title,
			Lines: out.Lines, Bars: out.Bars, Link: out.Link}, Note: out.Note, Image: image})
		sh.titles = append(sh.titles, sentPiece{Title: out.Title, Object: out.Object, At: out.At, Clusters: out.Clusters})
		for _, c := range out.Clusters {
			seen[c] = true
		}
	}
	var about []msgDraftAbout
	if d.About != "" {
		json.Unmarshal([]byte(d.About), &about)
	}
	for _, a := range about {
		seen[a.Cluster] = true
	}
	for c := range seen {
		sh.clusters = append(sh.clusters, c)
	}
	sort.Strings(sh.clusters)
	sh.pieces = len(m.Items)
	sh.msg = m
	sh.text, sh.html, sh.view, sh.preview = compose.RenderText(m), compose.RenderHTML(m), compose.RenderHTMLAs(m, compose.ImageData), compose.RenderHTMLPreview(m)
	return sh, nil
}

// composed is a sheet with the addresses of the moment and the print of the whole.
type composed struct {
	sheet
	channels []string
	from     string
	to       []string
	print    string
	reason   string // no_relay, no_recipient or no_subject: the sheet is made, nothing can be sent (no print)
}

// refusal is the error the send answers when the message cannot go for want of a relay, of an address or of a subject.
func (c composed) refusal() error {
	switch c.reason {
	case "no_relay":
		return api.Error(http.StatusConflict, "no_relay", "no mail relay is configured")
	case "no_recipient":
		return api.Error(http.StatusConflict, "no_recipient", "pick at least one mail channel that has an address")
	case "no_subject":
		return api.BadRequest("a message needs a subject")
	}
	return nil
}

// composeOf resolves the channels of the draft into addresses and prints what would go out: the subject, the sheet, the text, the
// images, the sender, the addresses and the channels. The same draft with the same teams gives the same print.
func (h *handlers) composeOf(r *http.Request, d store.MessageDraft) (composed, error) {
	var c composed
	var err error
	if c.sheet, err = h.sheetOf(r, d); err != nil {
		return c, err
	}
	if d.Channels != "" {
		json.Unmarshal([]byte(d.Channels), &c.channels)
	}
	// What is missing to send is a reason, not an error: the sheet and the text are made all the same (to copy, to export), without token.
	// The first of no_relay, no_recipient and no_subject is told; the send refuses with the error of the same name (see refusal).
	if h.reg.alerts == nil {
		c.reason = "no_relay"
	} else {
		switch c.from, c.to, err = h.reg.alerts.MailRecipients(c.channels); {
		case errors.Is(err, alerts.ErrNoRecipient):
			c.reason = "no_recipient"
		case errors.Is(err, alerts.ErrTooManyAddrs):
			return c, api.Error(http.StatusConflict, "too_many_recipients", err.Error())
		case err != nil:
			return c, api.Error(http.StatusConflict, "unknown_channel", err.Error())
		}
	}
	if c.reason == "" && strings.TrimSpace(d.Subject) == "" {
		c.reason = "no_subject"
	}
	if c.reason != "" {
		return c, nil
	}
	// The mail is built now, as it will be: an address that is not a plain one fails here, with its own code, before any token is made or burned.
	if _, err := composeBuild(h, c, c.from, c.to); err != nil {
		switch {
		case errors.Is(err, compose.ErrAddress):
			return c, api.Error(http.StatusConflict, "invalid_address", "an address of the mail configuration (the sender, or a recipient of the channels) is not a plain address (name@domain, no display name): correct it in alerts.mail or in the team, then preview again")
		case errors.Is(err, compose.ErrHeader):
			return c, api.BadRequest("the subject holds a line break")
		}
		return c, err
	}
	hs := sha256.New()
	for _, part := range append([]string{d.Lang, d.Subject, c.html, c.text, c.from, strings.Join(c.channels, "\n"), strings.Join(c.to, "\n")}, imagesOf(c.images)...) {
		hs.Write([]byte(strconv.Itoa(len(part)) + ":"))
		hs.Write([]byte(part))
	}
	c.print = hex.EncodeToString(hs.Sum(nil))
	return c, nil
}

func imagesOf(sums [][32]byte) []string {
	out := make([]string, len(sums))
	for i, s := range sums {
		out[i] = hex.EncodeToString(s[:])
	}
	return out
}

// draftToken is what a token of a draft is bound to in place of a cluster.
func draftToken(d store.MessageDraft) string { return "message:" + strconv.FormatInt(d.ID, 10) }

type msgPreviewOut struct {
	Token      string   `json:"token"`
	Print      string   `json:"print"`
	Expires    int64    `json:"expires"`
	Rev        int64    `json:"rev"`
	Subject    string   `json:"subject"`
	Text       string   `json:"text"`
	HTML       string   `json:"html"`
	Channels   []string `json:"channels"`
	Count      int      `json:"count"`
	Recipients []string `json:"recipients,omitempty"`
	Pieces     int      `json:"pieces"`
	Excluded   int      `json:"excluded"`
	Clusters   []string `json:"clusters"`
	// Reason says why there is no token: no_relay, no_recipient, no_subject (of the message), missing_role (Missing is not empty, or a
	// cluster the author does not see), not_operator (a free message, and the author operates nowhere); the sheet and the text are given
	// all the same. Missing is the clusters the message names that the author sees and does not operate (never a hidden one).
	Reason  string   `json:"reason,omitempty"`
	Missing []string `json:"missing"`
}

// roleGaps says, of the clusters a message names, those the author sees and does not operate (sorted as clusters is), and whether any
// cluster blocks the send (that one too, or one the author does not see: it is never named).
func (h *handlers) roleGaps(r *http.Request, clusters []string) (missing []string, blocked bool) {
	missing = []string{}
	me := h.s.User(r)
	for _, cl := range clusters {
		switch {
		case !h.visible(r, cl):
			blocked = true
		case me.RoleOn(cl) != auth.RoleOperator:
			blocked = true
			missing = append(missing, cl)
		}
	}
	return missing, blocked
}

// msgPreview makes the preview and keeps the reading on the draft. The addresses are given to an operator only: a reader reads how
// many there are.
func (h *handlers) msgPreview(w http.ResponseWriter, r *http.Request) {
	d, ok := h.msgDraftOf(w, r)
	if !ok {
		return
	}
	c, err := h.composeOf(r, d)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// No token for whoever cannot send: promoted later, they would send to addresses they were never shown. The reason is the first of
	// what is missing in the message, then of what is missing to the author.
	missing, blocked := h.roleGaps(r, c.clusters)
	reason := c.reason
	switch {
	case reason != "":
	case blocked:
		reason = "missing_role"
	case !h.s.User(r).Operates():
		reason = "not_operator"
	}
	var token string
	if reason == "" {
		token, err = h.issueToken(r.Context(), draftToken(d), d.Author, c.print)
		if err == nil {
			err = h.s.Store().SetMessageDraftSeen(r.Context(), d.ID, d.Rev, tokenID(token), c.print)
		}
	}
	if errors.Is(err, store.ErrStale) {
		h.s.Fail(w, r, api.Error(http.StatusConflict, "stale", "the draft was changed since you read it"))
		return
	} else if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	out := msgPreviewOut{Token: token, Print: c.print, Expires: h.s.Now().Add(execTokenLife).UnixMilli(), Rev: d.Rev, Subject: d.Subject, Text: c.text, HTML: c.preview,
		Channels: c.channels, Count: len(c.to), Pieces: c.pieces, Excluded: c.excluded, Clusters: c.clusters, Reason: reason, Missing: missing}
	// A hidden cluster is never named, nor one that left the configuration (the author does not see it).
	out.Clusters = []string{}
	for _, cl := range c.clusters {
		if h.visible(r, cl) {
			out.Clusters = append(out.Clusters, cl)
		}
	}
	if h.s.User(r).Operates() {
		out.Recipients = c.to
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// msgPiecesOrder puts the photos in the order of the ids sent, which must be all of them.
func (h *handlers) msgPiecesOrder(w http.ResponseWriter, r *http.Request) {
	d, ok := h.msgDraftWritable(w, r)
	if !ok {
		return
	}
	var b struct {
		IDs []int64 `json:"ids"`
	}
	if err := api.DecodeJSON(r, &b); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	switch err := h.s.Store().OrderMessagePieces(r.Context(), d.ID, b.IDs); {
	case errors.Is(err, store.ErrAlreadySent):
		h.s.Fail(w, r, errAlreadySent)
	case errors.Is(err, store.ErrOrder):
		h.s.Fail(w, r, api.BadRequest("ids are exactly the photos of the draft"))
	case err != nil:
		h.s.Fail(w, r, err)
	default:
		items, err := h.msgDraftPieces(r, d)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
	}
}

// composeBuild makes the mail of a composed message for the sender and the addresses given.
func composeBuild(h *handlers, c composed, from string, to []string) ([]byte, error) {
	return compose.Build(compose.Envelope{From: from, To: to, Now: h.s.Now()}, c.msg)
}
