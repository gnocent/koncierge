package clusters

import (
	"bytes"
	"errors"
	"net/http"
	"strconv"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// readingOf reads the reading that the path names, on the topic of the path: one that is not there, is of another topic, or is another's
// private one is as good as gone. May says whether the caller may change it: its author, or an operator of the cluster for a shared one.
func (h *handlers) readingOf(w http.ResponseWriter, r *http.Request, c *Cluster, topic string) (m store.MessageReading, ok bool) {
	id, err := strconv.ParseInt(r.PathValue("reading"), 10, 64)
	if err != nil {
		h.s.Fail(w, r, api.BadRequest("a reading is a number"))
		return m, false
	}
	m, err = h.s.Store().MessageReading(r.Context(), id)
	if err == nil && (m.Cluster != c.Cfg.ID || m.Topic != topic || !m.Shared && m.Author != h.s.User(r).Name) {
		err = store.ErrNotFound
	}
	if errors.Is(err, store.ErrNotFound) {
		err = api.NotFound("unknown reading")
	}
	if err != nil {
		h.s.Fail(w, r, err)
		return m, false
	}
	if m.Author != h.s.User(r).Name && h.s.User(r).RoleOn(c.Cfg.ID) != auth.RoleOperator {
		h.s.DeniedOn(r, c.Cfg.ID, "operator")
		api.WriteError(w, http.StatusForbidden, "forbidden", "only its author, or an operator for a shared reading, changes a reading")
		return m, false
	}
	return m, true
}

// readingsPut renames a reading and sets its scope; with spec it replaces the address too, which is refused (409) when the stored filters
// are held back from the caller: a renaming erases nothing, a new address would erase what the caller does not see.
func (h *handlers) readingsPut(w http.ResponseWriter, r *http.Request) {
	c, topic, ok := h.messageAccess(w, r)
	if !ok {
		return
	}
	var body readingBody
	if err := api.DecodeJSON(r, &body); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	name, err := cleanReadingName(body.Name)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	m, ok := h.readingOf(w, r, c, topic)
	if !ok {
		return
	}
	mv := h.maskView(r, topic)
	var spec []byte
	if len(bytes.TrimSpace(body.Spec)) > 0 && string(bytes.TrimSpace(body.Spec)) != "null" {
		if readingStoredWithheld(m, mv) {
			h.s.Fail(w, r, api.Error(http.StatusConflict, "filters_withheld", "the filters of this reading are not shown to you: you may rename it or change its scope, not replace its address"))
			return
		}
		if _, spec, err = parseReadingSpec(body.Spec); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	shared := m.Shared // a rename that does not say the scope keeps it
	if body.Shared != nil {
		shared = *body.Shared
	}
	next, err := h.s.Store().UpdateMessageReading(r.Context(), m.ID, name, shared, spec)
	switch {
	case errors.Is(err, store.ErrExists):
		h.s.Fail(w, r, api.Error(http.StatusConflict, "reading_exists", "that author keeps a reading of that name on this topic"))
		return
	case errors.Is(err, store.ErrNotFound):
		h.s.Fail(w, r, api.NotFound("unknown reading"))
		return
	case err != nil:
		h.s.Fail(w, r, err)
		return
	}
	h.s.Audit(r, "messages.saved.update", c.Cfg.ID+"/"+topic, map[string]any{"id": next.ID, "name": next.Name, "shared": next.Shared, "address_replaced": spec != nil})
	api.WriteJSON(w, http.StatusOK, h.readingView(r, mv, next))
}

// readingsDelete removes a reading.
func (h *handlers) readingsDelete(w http.ResponseWriter, r *http.Request) {
	c, topic, ok := h.messageAccess(w, r)
	if !ok {
		return
	}
	m, ok := h.readingOf(w, r, c, topic)
	if !ok {
		return
	}
	if err := h.s.Store().DeleteMessageReading(r.Context(), m.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
		h.s.Fail(w, r, err)
		return
	}
	h.s.Audit(r, "messages.saved.delete", c.Cfg.ID+"/"+topic, map[string]any{"id": m.ID, "name": m.Name})
	w.WriteHeader(http.StatusNoContent)
}
