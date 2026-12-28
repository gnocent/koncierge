package clusters

import (
	"cmp"
	"net/http"
	"slices"

	"koncierge/internal/api"
	"koncierge/internal/model"
)

// What each team owns across the clusters, on the names that their last reading holds, and what no team owns.

// spreadSample is how many of the most widespread names without a team are listed.
const spreadSample = 4

type reachCount struct {
	ID     string `json:"id"`
	Topics int    `json:"topics"`
	Groups int    `json:"groups"`
}

type reachTeam struct {
	Name     string       `json:"name"`
	Clusters []reachCount `json:"clusters"`
}

type reachSpread struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Clusters int    `json:"clusters"`
}

type reachNone struct {
	Clusters    []reachCount  `json:"clusters"`
	Spread      []reachSpread `json:"spread"`
	SpreadTotal int           `json:"spread_total"`
}

// reachStale is a cluster whose counts stand on an old reading, with its date.
type reachStale struct {
	ID string `json:"id"`
	At int64  `json:"at"`
}

type teamReach struct {
	Teams []reachTeam `json:"teams"`
	None  reachNone   `json:"none"`
	// Unread are the clusters never read, absent from the counts; GroupsIncomplete those whose consumer groups are
	// not all listed.
	Unread           []string `json:"unread"`
	GroupsIncomplete []string `json:"groups_incomplete"`
	// Stale are counted, on a reading of more than 5 minutes.
	Stale   []reachStale `json:"stale"`
	Partial bool         `json:"partial,omitempty"`
}

func teamReachOf(teams *model.Teams, clusters []ruleObjects) *teamReach {
	names := teams.Names()
	out := &teamReach{Teams: make([]reachTeam, len(names)), None: reachNone{Clusters: []reachCount{}, Spread: []reachSpread{}}, Unread: []string{}, GroupsIncomplete: []string{}, Stale: []reachStale{}}
	at := map[string]int{}
	for i, name := range names {
		out.Teams[i], at[name] = reachTeam{Name: name, Clusters: []reachCount{}}, i
	}
	spread := map[teamObjectRef]int{}
	for _, c := range clusters {
		if c.Unread {
			out.Unread = append(out.Unread, c.Cluster)
			continue
		}
		if c.StaleAt != 0 {
			out.Stale = append(out.Stale, reachStale{c.Cluster, c.StaleAt})
		}
		if c.GroupsIncomplete {
			out.GroupsIncomplete = append(out.GroupsIncomplete, c.Cluster)
		}
		none := reachCount{ID: c.Cluster}
		owned := make([]reachCount, len(names))
		for i := range owned {
			owned[i].ID = c.Cluster
		}
		count := func(kind, name, team string) *reachCount {
			if i, ok := at[team]; ok {
				return &owned[i]
			}
			spread[teamObjectRef{kind, name}]++
			return &none
		}
		for _, name := range c.Topics {
			count(objTopic, name, teams.Topic(name)).Topics++
		}
		for _, name := range c.Groups {
			count(objGroup, name, teams.Group(name)).Groups++
		}
		for i := range owned {
			out.Teams[i].Clusters = append(out.Teams[i].Clusters, owned[i])
		}
		out.None.Clusters = append(out.None.Clusters, none)
	}
	for o, n := range spread {
		out.None.Spread = append(out.None.Spread, reachSpread{Name: o.Name, Kind: o.Kind, Clusters: n})
	}
	slices.SortFunc(out.None.Spread, func(a, b reachSpread) int {
		return cmp.Or(cmp.Compare(b.Clusters, a.Clusters), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Kind, b.Kind))
	})
	out.None.SpreadTotal = len(out.None.Spread)
	out.None.Spread = out.None.Spread[:min(len(out.None.Spread), spreadSample)]
	return out
}

// teamsReach serves GET /teams/reach.
func (h *handlers) teamsReach(w http.ResponseWriter, r *http.Request) {
	clusters, partial := h.ruleClusters(r)
	out := teamReachOf(h.reg.teamsNow(), clusters)
	out.Partial = partial
	api.WriteJSON(w, http.StatusOK, out)
}
