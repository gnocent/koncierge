package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"koncierge/internal/alerts"
	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// The journal of the sent messages is kept for the operators, as the audit is: a message that names clusters is seen by the
// accounts that operate every one of them; a free message (no cluster) by its author when they operate somewhere, and by the super
// administrators. Whoever does not see a line is not told it exists.

const (
	sentDefaultLimit = 200
	sentMaxLimit     = 500
	sentBatch        = 200  // heads read at a time
	sentMaxLook      = 5000 // heads looked at, at most, for one call
)

func registerComposeSent(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/messages/sent", api.Reader, h.msgSentList)
}

// sentOut is a line of the journal: the exact text, the list of the photos, the addresses; no image.
type sentOut struct {
	ID         int64           `json:"id"`
	Author     string          `json:"author"`
	State      string          `json:"state"`
	Reason     string          `json:"reason,omitempty"`
	At         int64           `json:"at"`
	Subject    string          `json:"subject"`
	Text       string          `json:"text,omitempty"`
	Pieces     json.RawMessage `json:"pieces"`
	Channels   json.RawMessage `json:"channels"`
	Recipients json.RawMessage `json:"recipients"`
	Clusters   json.RawMessage `json:"clusters"`
	About      json.RawMessage `json:"about"`
	Audit      int64           `json:"audit"`
	// Draft is the draft the message was made from, 0 once it is gone; Template is empty on the lines written before it was kept.
	Draft    int64  `json:"draft"`
	Template string `json:"template"`
	// Refused is the recipient the relay refused, when it did (read with the addresses, which the line shows).
	Refused *refusedOut `json:"refused,omitempty"`
}

// jsonOr is a JSON text kept in the base, or the empty value of its kind when it is empty or not valid.
func jsonOr(s, empty string) json.RawMessage {
	if json.Valid([]byte(s)) {
		return json.RawMessage(s)
	}
	return json.RawMessage(empty)
}

// sentSeen says whether the caller reads the line of the journal.
// A cluster the configuration no longer has is read by no role: the line is the super administrators' and its author's.
func (h *handlers) sentSeen(r *http.Request, me auth.User, m store.MessageSent) bool {
	var named []string
	json.Unmarshal([]byte(m.Clusters), &named)
	if len(named) == 0 {
		return me.Super || (m.Author == me.Name && me.Operates())
	}
	for _, c := range named {
		if _, there := h.reg.Get(c); !there {
			if me.Super || m.Author == me.Name {
				continue // the removed cluster is not the caller's to judge; the others still are
			}
			return false
		}
		if !h.visible(r, c) || me.RoleOn(c) != auth.RoleOperator {
			return false
		}
	}
	return true
}

// sentLineOut is a line as it is given to whoever reads it.
func (h *handlers) sentLineOut(ctx context.Context, m store.MessageSent) (sentOut, error) {
	out := sentOut{ID: m.ID, Author: m.Author, State: m.State, Reason: m.Reason, At: m.At, Subject: m.Subject, Text: m.Text,
		Pieces: jsonOr(m.Pieces, "[]"), Channels: jsonOr(m.Channels, "[]"), Recipients: jsonOr(m.Recipients, "[]"), Clusters: jsonOr(m.Clusters, "[]"),
		About: jsonOr(m.About, "[]"), Audit: m.Audit, Template: m.Template}
	if m.State == alerts.MailFailed {
		out.Refused = refusedOf(m.RefusedAddr, m.RefusedCode)
	}
	if m.Draft != 0 {
		switch _, err := h.s.Store().MessageDraft(ctx, m.Draft); {
		case err == nil:
			out.Draft = m.Draft
		case !errors.Is(err, store.ErrNotFound):
			return out, err
		}
	}
	return out, nil
}

// msgSentList gives the lines of the journal the caller may read, the last first. since (Unix ms) and limit narrow the list;
// id asks for one line, under the same rights.
func (h *handlers) msgSentList(w http.ResponseWriter, r *http.Request) {
	var since int64
	if v := r.URL.Query().Get("since"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			h.s.Fail(w, r, api.BadRequest("since is a date in milliseconds"))
			return
		}
		since = n
	}
	limit, err := api.IntParam(r, "limit", sentDefaultLimit, 1, sentMaxLimit)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	me := h.s.User(r)
	if v := r.URL.Query().Get("id"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			h.s.Fail(w, r, api.BadRequest("id is the number of a sent message"))
			return
		}
		items := []sentOut{}
		m, err := h.s.Store().MessageSent(r.Context(), id)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			h.s.Fail(w, r, err)
			return
		}
		if err == nil && h.sentSeen(r, me, m) {
			line, err := h.sentLineOut(r.Context(), m)
			if err != nil {
				h.s.Fail(w, r, err)
				return
			}
			items = append(items, line)
		}
		api.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
		return
	}
	// The heads are read by batches, without their texts, until the page is full or the bound of what is looked at is reached; only the lines
	// kept are read whole.
	var kept []int64
	var curMs, curID int64
	for looked := 0; len(kept) < limit && looked < sentMaxLook; looked += sentBatch {
		heads, err := h.s.Store().MessageSentHeads(r.Context(), since, curMs, curID, sentBatch)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		for _, m := range heads {
			if len(kept) < limit && h.sentSeen(r, me, m) {
				kept = append(kept, m.ID)
			}
		}
		if len(heads) < sentBatch {
			break
		}
		last := heads[len(heads)-1]
		curMs, curID = last.At, last.ID
	}
	items := []sentOut{}
	for _, id := range kept {
		m, err := h.s.Store().MessageSent(r.Context(), id)
		if errors.Is(err, store.ErrNotFound) {
			continue // pruned since
		} else if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		line, err := h.sentLineOut(r.Context(), m)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		items = append(items, line)
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}
