package clusters

import (
	"net/http"

	"koncierge/internal/api"
	"koncierge/internal/store"
)

// registerHolders adds the route of "held since" (v33, lot B3c): who holds each partition of a group and since when. The page of the
// members asks for it alone, so the page of the group does not wait for a reading of the history.
func registerHolders(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/groups/{name}/holders", api.Reader, h.groupHolders)
}

// groupHolders answers with store.GroupHolders at the date of the view. The group is looked up as the page of the group looks it up
// (unknown: 404). A group that was not described (the right to describe it is missing, or its coordinator is not reached) has no
// holder said: the answer is empty, never a guess from an older reading.
func (h *handlers) groupHolders(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	name := r.PathValue("name")
	g, _ := c.groupOrLost(r.Context(), v, name)
	if g == nil {
		h.s.Fail(w, r, api.NotFound("unknown group"))
		return
	}
	out := &store.GroupHolders{Holders: []store.Holder{}, Unread: c.hist == nil || g.Undescribed}
	if !out.Unread {
		got, err := c.hist.GroupHolders(r.Context(), name, v.At)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		out = got
	}
	api.WriteJSON(w, http.StatusOK, out)
}
