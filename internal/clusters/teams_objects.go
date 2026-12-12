package clusters

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/security"
)

// The inventory of what the teams own, flat and paginated (the Objects view of the teams): topics (not the internal ones),
// groups and principals, each with its team and, for a topic and a group, its rate.

const (
	objTopic     = "topic"
	objGroup     = "group"
	objPrincipal = "principal"
)

// teamObject is one line of the inventory.
type teamObject struct {
	Type string `json:"type"`
	Name string `json:"name"`
	// Team is absent for what no team owns.
	Team string `json:"team,omitempty"`
	// Rate is msg/s: written for a topic, read for a group; absent for a principal and when the rate is not known.
	Rate *float64 `json:"rate,omitempty"`
}

// teamCount is the number of objects a team owns in the facet.
type teamCount struct {
	Name string `json:"name"`
	N    int    `json:"n"`
}

// teamObjects serves GET /teams/objects: type, team (- for what no team owns), q, sort (name, team or rate; rate by
// default, greatest first), desc, limit (100 by default), offset and the date as /teams.
func (h *handlers) teamObjects(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	query := r.URL.Query()
	kind := query.Get("type")
	if kind != "" && !slices.Contains([]string{objTopic, objGroup, objPrincipal}, kind) {
		h.s.Fail(w, r, api.BadRequest("invalid type="+kind))
		return
	}
	sortBy := query.Get("sort")
	if sortBy == "" {
		sortBy = "rate"
	}
	if !slices.Contains([]string{"name", "team", "rate"}, sortBy) {
		h.s.Fail(w, r, api.BadRequest("invalid sort="+sortBy))
		return
	}
	desc := api.BoolParam(r, "desc", sortBy == "rate")
	limit, err := api.IntParam(r, "limit", 100, 1, 10000)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	offset, err := api.IntParam(r, "offset", 0, 0, 1<<30)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	team, byTeam := teamParam(r)
	q := strings.ToLower(query.Get("q"))

	teams := h.reg.teamsNow()
	ctx, cancel := context.WithTimeout(r.Context(), readBudget)
	defer cancel()
	acls, users := c.readACLs(ctx), c.readUsers(ctx)

	all := make([]teamObject, 0, len(v.Topology.Topics)+len(v.Topology.Groups))
	for i := range v.Topology.Topics {
		if tp := &v.Topology.Topics[i]; !tp.Internal {
			all = append(all, teamObject{Type: objTopic, Name: tp.Name, Team: teams.Topic(tp.Name)})
		}
	}
	for i := range v.Topology.Groups {
		g := v.Topology.Groups[i].Name
		all = append(all, teamObject{Type: objGroup, Name: g, Team: teams.Group(g)})
	}
	for p := range principalSet(acls, users) {
		all = append(all, teamObject{Type: objPrincipal, Name: p, Team: teams.Principal(p)})
	}
	// The rates the collection holds, at the date of the view; a group reads the sum of what it reads of its topics.
	if in, err := c.input(ctx, v); err == nil && in.Rates != nil {
		read := map[string]float64{}
		for _, l := range in.Lags {
			if !l.RateUnknown {
				read[l.Group] += l.Rate
			}
		}
		for i := range all {
			o := &all[i]
			switch o.Type {
			case objTopic:
				if rate, known := in.Rates[o.Name]; known {
					o.Rate = &rate
				}
			case objGroup:
				if rate, known := read[o.Name]; known {
					o.Rate = &rate
				}
			}
		}
	}

	// Each facet counts with every filter but its own.
	counts := map[string]int{}
	perTeam := map[string]int{}
	kept := make([]teamObject, 0, len(all))
	for _, o := range all {
		if q != "" && !strings.Contains(strings.ToLower(o.Name), q) {
			continue
		}
		matchTeam, matchType := !byTeam || o.Team == team, kind == "" || o.Type == kind
		if matchTeam {
			counts[o.Type]++
		}
		if matchType {
			perTeam[o.Team]++
		}
		if matchTeam && matchType {
			kept = append(kept, o)
		}
	}
	slices.SortFunc(kept, func(a, b teamObject) int { return compareObjects(a, b, sortBy, desc) })
	page := []teamObject{}
	if offset < len(kept) {
		page = kept[offset:min(len(kept), offset+limit)]
	}
	facet := make([]teamCount, 0, len(teams.Names()))
	for _, name := range teams.Names() {
		facet = append(facet, teamCount{name, perTeam[name]})
	}
	api.WriteJSON(w, http.StatusOK, struct {
		At     int64          `json:"at"`
		Live   bool           `json:"live"`
		Total  int            `json:"total"`
		Offset int            `json:"offset"`
		Counts map[string]int `json:"counts"`
		// Teams and None are the facet of the teams: what each one owns after the type and the search, whatever the team asked.
		Teams []teamCount `json:"teams"`
		None  int         `json:"none"`
		// Principals says how the ACLs were read: ok, or what stopped it.
		Principals security.State `json:"principals"`
		Items      []teamObject   `json:"items"`
	}{v.At, v.Live, len(kept), offset,
		map[string]int{objTopic: counts[objTopic], objGroup: counts[objGroup], objPrincipal: counts[objPrincipal]},
		facet, perTeam[""], security.StateOf(acls.err), page})
}

// compareObjects orders by the key, then by name and type; an unknown rate comes last whatever the direction.
func compareObjects(a, b teamObject, key string, desc bool) int {
	sign := 1
	if desc {
		sign = -1
	}
	switch key {
	case "team":
		if c := strings.Compare(a.Team, b.Team); c != 0 {
			return sign * c
		}
	case "rate":
		switch {
		case a.Rate == nil && b.Rate != nil:
			return 1
		case a.Rate != nil && b.Rate == nil:
			return -1
		case a.Rate != nil && *a.Rate != *b.Rate:
			if *a.Rate < *b.Rate {
				return -sign
			}
			return sign
		}
	}
	if c := strings.Compare(a.Name, b.Name); c != 0 {
		if key == "name" {
			return sign * c
		}
		return c
	}
	return strings.Compare(a.Type, b.Type)
}
