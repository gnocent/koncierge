package clusters

import (
	"cmp"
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
	// Rule is the pattern of the team that took it.
	Rule       string `json:"rule,omitempty"`
	Bytes      *int64 `json:"bytes,omitempty"`
	Partitions int    `json:"partitions,omitempty"`
	AgeS       *int64 `json:"age_s,omitempty"`
	Stopped    bool   `json:"stopped,omitempty"`
	Late       bool   `json:"late,omitempty"`
	Level      string `json:"level,omitempty"`
	// Links counts the readers of a topic, the topics of a group.
	Links *int `json:"links,omitempty"`
	// Proposed is the rule to offer to what no team owns, with propose=true.
	Proposed *teamProposal `json:"proposed,omitempty"`
}

type teamProposal struct {
	Kind    string `json:"kind"`
	Pattern string `json:"pattern"`
}

// proposeLimit bounds a page with propose=true: each rule is tried on every name of every cluster.
const proposeLimit = 100

// askedTeams reads ?team=: several names, repeated or separated by commas, - for what no team owns; nil keeps all.
// A repeated parameter and the name of a team are taken as they are, since a name may hold a comma.
func askedTeams(values, names []string) map[string]bool {
	if len(values) == 1 && !slices.Contains(names, values[0]) {
		values = strings.Split(values[0], ",")
	}
	var out map[string]bool
	for _, v := range values {
		if v == "" {
			continue
		}
		if out == nil {
			out = map[string]bool{}
		}
		if v == "-" {
			v = ""
		}
		out[v] = true
	}
	return out
}

// teamCount is the number of objects a team owns in the facet.
type teamCount struct {
	Name string `json:"name"`
	N    int    `json:"n"`
}

// teamObjects serves GET /teams/objects: type and team (several of each; - for what no team owns), q, sort (name, team,
// rate or todo; rate by default, greatest first), desc, limit (100 by default), offset and the date as /teams.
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
	var kinds []string
	if asked := query.Get("type"); asked != "" {
		kinds = strings.Split(asked, ",")
		for _, k := range kinds {
			if !slices.Contains([]string{objTopic, objGroup, objPrincipal}, k) {
				h.s.Fail(w, r, api.BadRequest("invalid type="+asked))
				return
			}
		}
	}
	sortBy := query.Get("sort")
	if sortBy == "" {
		sortBy = "rate"
	}
	if !slices.Contains([]string{"name", "team", "rate", "todo"}, sortBy) {
		h.s.Fail(w, r, api.BadRequest("invalid sort="+sortBy))
		return
	}
	desc := api.BoolParam(r, "desc", sortBy == "rate")
	propose, most := api.BoolParam(r, "propose", false), 10000
	if propose {
		most = proposeLimit
	}
	limit, err := api.IntParam(r, "limit", 100, 1, most)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	offset, err := api.IntParam(r, "offset", 0, 0, 1<<30)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	q := strings.ToLower(query.Get("q"))

	teams := h.reg.teamsNow()
	asked := askedTeams(query["team"], teams.Names())
	ctx, cancel := context.WithTimeout(r.Context(), readBudget)
	defer cancel()
	acls, users := c.readACLs(ctx), c.readUsers(ctx)

	facts, in, lv, err := h.teamReading(r.Context(), c, v)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	levels := map[string]string{} // of the topics
	if in.Topology != nil {
		for _, f := range facts.Topics {
			levels[f.Name] = levelOfTopic(lv, f.Name).State
		}
	}
	readers := map[string]int{}
	for _, l := range in.Lags {
		readers[l.Topic]++
	}
	links := func(n int) *int {
		if in.Topology == nil {
			return nil
		}
		return &n
	}

	all := make([]teamObject, 0, len(facts.Topics)+len(facts.Groups))
	for _, f := range facts.Topics {
		_, rule := teams.TopicRule(f.Name)
		all = append(all, teamObject{Type: objTopic, Name: f.Name, Team: f.Team, Rule: rule, Rate: f.Rate, Bytes: f.Bytes,
			Partitions: f.Partitions, Level: levels[f.Name], Links: unseenReaders(links(readers[f.Name]), facts.ReadsUnknown)})
	}
	for _, f := range facts.Groups {
		_, rule := teams.GroupRule(f.Name)
		all = append(all, teamObject{Type: objGroup, Name: f.Name, Team: f.Team, Rule: rule, Rate: f.Rate, AgeS: f.AgeS,
			Stopped: f.Stopped, Late: f.Late, Level: f.Level, Links: links(len(f.Reads))})
	}
	for p := range principalSet(acls, users) {
		team, rule := teams.PrincipalRule(p)
		all = append(all, teamObject{Type: objPrincipal, Name: p, Team: team, Rule: rule})
	}

	// Each facet counts with every filter but its own.
	counts := map[string]int{}
	perTeam := map[string]int{}
	kept := make([]teamObject, 0, len(all))
	for _, o := range all {
		if q != "" && !strings.Contains(strings.ToLower(o.Name), q) {
			continue
		}
		matchTeam, matchType := asked == nil || asked[o.Team], kinds == nil || slices.Contains(kinds, o.Type)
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
	// What the proposals do not count, as /teams/rule says it.
	var partial bool
	var unread, incomplete []string
	if propose {
		var clusters []ruleObjects
		clusters, partial = h.ruleClusters(r)
		for _, c := range clusters {
			if c.Unread {
				unread = append(unread, c.Cluster)
			}
			if c.GroupsIncomplete {
				incomplete = append(incomplete, c.Cluster)
			}
		}
		trial := newRuleTrial(teams, clusters)
		for i := range page {
			o := &page[i]
			if o.Team != "" || o.Type == objPrincipal {
				continue
			}
			// Without a pattern, nothing can be invalid but a name too long to be one.
			if a, err := trial.try(teamObjectRef{o.Type, o.Name}, "", ""); err == nil {
				if p := a.proposed(); p != nil {
					o.Proposed = &teamProposal{p.Kind, p.Pattern}
				}
			}
		}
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
		// Partial, Unread and GroupsIncomplete are those of /teams/rule, with propose=true only.
		Partial          bool     `json:"partial,omitempty"`
		Unread           []string `json:"unread,omitempty"`
		GroupsIncomplete []string `json:"groups_incomplete,omitempty"`
	}{v.At, v.Live, len(kept), offset,
		map[string]int{objTopic: counts[objTopic], objGroup: counts[objGroup], objPrincipal: counts[objPrincipal]},
		facet, perTeam[""], security.StateOf(acls.err), page, partial, unread, incomplete})
}

// compareObjects orders by the key, then by name and type; an unknown rate comes last whatever the direction.
func compareObjects(a, b teamObject, key string, desc bool) int {
	sign := 1
	if desc {
		sign = -1
	}
	switch key {
	case "todo":
		return sign * todoOrder(a, b)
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

// todoOrder puts first what no team owns, then the oldest delay, the largest, then by name and type.
func todoOrder(a, b teamObject) int {
	owned := func(o teamObject) int {
		if o.Team == "" {
			return 0
		}
		return 1
	}
	age := func(o teamObject) int64 {
		if o.AgeS == nil {
			return -1
		}
		return *o.AgeS
	}
	return cmp.Or(cmp.Compare(owned(a), owned(b)), cmp.Compare(age(b), age(a)), cmp.Compare(orZero(b.Bytes), orZero(a.Bytes)),
		strings.Compare(a.Name, b.Name), strings.Compare(a.Type, b.Type))
}

// unseenReaders is the count of the readers of a topic: none found is not said when a consumer group was not read.
func unseenReaders(n *int, unknown bool) *int {
	if unknown && n != nil && *n == 0 {
		return nil
	}
	return n
}
