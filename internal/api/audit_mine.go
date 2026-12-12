package api

import (
	"net/http"
	"slices"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// mineScope is what a person reads of their own actions: the entries without a cluster, and those of the clusters where they have
// a role (a reader included), never those of a cluster they have none on.
func mineScope(me auth.User) (hidden, visible []string, visibleOnly bool) {
	for id, role := range me.Clusters {
		if role == auth.RoleNone {
			hidden = append(hidden, id)
		} else if me.Role == auth.RoleNone {
			visible = append(visible, id)
		}
	}
	slices.Sort(hidden)
	slices.Sort(visible)
	return hidden, visible, me.Role == auth.RoleNone
}

// handleAuditMine is "Mes actions", open to every account: the entries of the caller and those that name them as the requester
// (a request that someone else refused), on the clusters where they have a role and outside any cluster, except the failed logins
// (their actor is the name that was typed, maybe another person's). The filters are those of the journal but the author and the
// changes; via keeps one way in: ui, assistant, platform.
func (s *Server) handleAuditMine(w http.ResponseWriter, r *http.Request) {
	limit, err := IntParam(r, "limit", 100, 1, store.MaxAuditPage)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	var before int64
	if v := r.URL.Query().Get("before"); v != "" {
		if before, err = parseCursorID(v); err != nil {
			s.Fail(w, r, err)
			return
		}
	}
	filters, err := parseAuditFilters(r)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	via := r.URL.Query().Get("via")
	if via != "" && !slices.Contains([]string{store.ViaUI, store.ViaAssistant, store.ViaPlatform}, via) {
		s.Fail(w, r, BadRequest("invalid via="+via+" (expected ui, assistant or platform)"))
		return
	}
	me := s.User(r)
	q := filters.Query
	q.Actor, q.Mine, q.Via, q.Before, q.Limit = "", me.Name, via, before, limit
	q.Hidden, q.Visible, q.VisibleSet = mineScope(me)
	q.Clusters = filters.Clusters
	entries := []store.AuditEntry{}
	var page store.AuditPage
	if filters.Show != ShowChanges && !filters.Unknown { // there is no change in "Mes actions"
		if page, err = s.store.AuditsFind(r.Context(), q); err != nil {
			s.Fail(w, r, err)
			return
		}
		entries = page.Entries
	}
	items := MergeAudit(MergeInput{Gestures: store.AuditPage{Entries: entries, Stopped: page.Stopped, Cursor: page.Cursor, ScannedTo: page.ScannedTo}, Before: before, Limit: limit}).Items
	for i := range items {
		items[i].Details = visibleClusters(me, items[i].Details)
	}
	WriteJSON(w, http.StatusOK, items)
}
