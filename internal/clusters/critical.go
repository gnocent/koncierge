package clusters

import (
	"errors"
	"net/http"

	"koncierge/internal/api"
	"koncierge/internal/store"
)

// The mark "critical" is what an operator says of a topic or a group in Koncierge: it passes first in the
// next actions. It is not Kafka's, nothing is written there, and so it has neither plan nor approval: a
// line of the audit trail (critical.update) is its only trace. Reading it is open to the readers, putting
// it and removing it to the operators of the cluster.

// criticalOut is a mark, in the answers of the routes of the mark.
type criticalOut struct {
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Critical bool   `json:"critical"`
	// Author put it, at Updated (Unix ms).
	Author  string `json:"author,omitempty"`
	Updated int64  `json:"updated,omitempty"`
	// Orphan says that the object is gone: its mark stays until someone removes it.
	Orphan bool `json:"orphan,omitempty"`
}

func registerCritical(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/critical", api.Reader, h.criticalList)
	s.Handle("PUT /api/v1/clusters/{id}/topics/{name}/critical", api.Operator, h.criticalPut(store.CriticalTopic))
	s.Handle("PUT /api/v1/clusters/{id}/groups/{name}/critical", api.Operator, h.criticalPut(store.CriticalGroup))
}

// criticalSet reads the marks of a cluster for the objects of a kind, once: the lists ask it once a call,
// never once a row.
func (h *handlers) criticalSet(r *http.Request, cluster, kind string) (map[string]bool, error) {
	marks, err := h.s.Store().CriticalMarks(r.Context(), cluster, kind)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(marks))
	for _, m := range marks {
		out[m.Name] = true
	}
	return out, nil
}

// isCritical says whether one object carries the mark.
func (h *handlers) isCritical(r *http.Request, cluster, kind, name string) (bool, error) {
	_, err := h.s.Store().CriticalMark(r.Context(), cluster, kind, name)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, store.ErrNotFound):
		return false, nil
	}
	return false, err
}

// criticalList lists the marks of a cluster, topics then groups: kind narrows it to one, orphan=true keeps
// those whose object is gone.
func (h *handlers) criticalList(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	kind := r.URL.Query().Get("kind")
	if kind != "" && kind != store.CriticalTopic && kind != store.CriticalGroup {
		h.s.Fail(w, r, api.BadRequest("kind must be topic or group"))
		return
	}
	marks, err := h.s.Store().CriticalMarks(r.Context(), c.Cfg.ID, kind)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	onlyOrphans := api.BoolParam(r, "orphan", false)
	items := make([]criticalOut, 0, len(marks))
	for _, m := range marks {
		orphan := (m.Kind == store.CriticalTopic && v.Topology.Topic(m.Name) == nil) || (m.Kind == store.CriticalGroup && v.Topology.Group(m.Name) == nil)
		if onlyOrphans && !orphan {
			continue
		}
		items = append(items, criticalOf(m, orphan))
	}
	page, err := api.Paginate(r, items)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, page)
}

func criticalOf(m store.CriticalMark, orphan bool) criticalOut {
	return criticalOut{Kind: m.Kind, Name: m.Name, Critical: true, Author: m.Author, Updated: m.Updated, Orphan: orphan}
}

// criticalPut puts the mark on a topic or a group, or removes it. Putting it on an object that does not
// exist is refused (404); removing it is always allowed, which is how the mark of an object that is gone
// is cleared. Doing what is already done changes nothing and writes no line of audit.
func (h *handlers) criticalPut(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, ok := h.cluster(w, r)
		if !ok {
			return
		}
		var body struct {
			Critical *bool `json:"critical"`
		}
		if err := api.DecodeJSON(r, &body); err != nil {
			h.s.Fail(w, r, err)
			return
		}
		if body.Critical == nil {
			h.s.Fail(w, r, api.BadRequest("critical is required: true to mark, false to unmark"))
			return
		}
		v, ok := h.resolve(w, r, c)
		if !ok {
			return
		}
		name := r.PathValue("name")
		gone := (kind == store.CriticalTopic && v.Topology.Topic(name) == nil) || (kind == store.CriticalGroup && v.Topology.Group(name) == nil)
		if gone && *body.Critical {
			h.s.Fail(w, r, api.NotFound("unknown "+kind))
			return
		}
		changed, err := h.s.Store().SetCritical(r.Context(), c.Cfg.ID, kind, name, h.s.User(r).Name, *body.Critical)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		if changed {
			c.topoMemo.drop()
			h.s.Audit(r, "critical.update", c.Cfg.ID+"/"+name, map[string]any{"kind": kind, "critical": *body.Critical})
		}
		out := criticalOut{Kind: kind, Name: name}
		if *body.Critical {
			m, err := h.s.Store().CriticalMark(r.Context(), c.Cfg.ID, kind, name)
			if err != nil {
				h.s.Fail(w, r, err)
				return
			}
			out = criticalOf(m, false)
		}
		api.WriteJSON(w, http.StatusOK, out)
	}
}
