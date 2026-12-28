package clusters

import (
	"cmp"
	"net/http"
	"strconv"

	"koncierge/internal/api"
	"koncierge/internal/diag"
	"koncierge/internal/model"
)

// How many topics a broker of a place gives, by default and at most.
const (
	placeTopics    = 3
	maxPlaceTopics = 20
)

// placeTopics answers the heaviest topics of each broker of a place, in one request for all of them.
func (h *handlers) placeTopics(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	scope, name := cmp.Or(q.Get("scope"), diag.ScopeCluster), q.Get("name")
	switch scope {
	case diag.ScopeCluster:
		if name != "" {
			h.s.Fail(w, r, api.BadRequest("scope cluster takes no name"))
			return
		}
	case diag.ScopeRack, diag.ScopeMachine, diag.ScopeBroker:
		if name == "" {
			h.s.Fail(w, r, api.BadRequest("name is required with scope "+scope))
			return
		}
	default:
		h.s.Fail(w, r, api.BadRequest("scope must be cluster, rack, machine or broker"))
		return
	}
	by := cmp.Or(q.Get("by"), diag.PlaceByLed)
	if by != diag.PlaceByLed && by != diag.PlaceByBytes && by != diag.PlaceByCopies {
		h.s.Fail(w, r, api.BadRequest("by must be led, bytes or copies"))
		return
	}
	top := placeTopics
	if s := q.Get("top"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 || n > maxPlaceTopics {
			h.s.Fail(w, r, api.BadRequest("top must be a number from 0 to "+strconv.Itoa(maxPlaceTopics)))
			return
		}
		top = n
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	known, err := c.hist.KnownBrokers(r.Context(), v.At)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	families := model.NewFamilies(c.Cfg.Families)
	view, found := diag.PlaceTopics(diag.Input{Topology: v.Topology, Hosts: c.Cfg.Hosts, Known: known, Stale: v.stale()},
		scope, name, by, top, families.Topic)
	if !found {
		h.s.Fail(w, r, api.NotFound("unknown "+scope))
		return
	}
	api.WriteJSON(w, http.StatusOK, struct {
		At   int64 `json:"at"`
		Live bool  `json:"live"`
		diag.PlaceView
	}{v.At, v.Live, view})
}
