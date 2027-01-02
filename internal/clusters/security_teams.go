package clusters

import (
	"context"
	"net/http"

	"koncierge/internal/api"
	"koncierge/internal/security"
)

// SecurityTeamsBody is who may write and read the topics of which team: absent when the ACLs are not read.
// Exported so that the embedded pointer can be decoded.
type SecurityTeamsBody struct {
	security.TeamRights
	// AllTopics says that no topic is hidden from Koncierge, null when its account is not known.
	AllTopics *bool `json:"all_topics"`
	// TopologyAt dates the topics counted (Unix ms), absent when they are not read.
	TopologyAt int64 `json:"topology_at,omitempty"`
}

type teamsOut struct {
	readState
	*SecurityTeamsBody
}

// securityTeams is the drawing of the rights by team. It is a route of its own: the rights of the other axes are read every
// half minute, and none of them pays for this count.
func (h *handlers) securityTeams(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	f, err := aclFilter(r)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	team, byTeam := teamParam(r)
	ctx, cancel := context.WithTimeout(r.Context(), readBudget)
	defer cancel()
	acls := c.readACLs(ctx)
	out := teamsOut{readState: stateOf(acls.err, acls.at)}
	if acls.usable() {
		shown, _ := c.shownSettings(r.Context(), h.s.Store())
		out.SecurityTeamsBody = h.teamsOfCluster(c, acls, shown, f, team, byTeam)
	}
	api.WriteJSON(w, http.StatusOK, out)
}

func (h *handlers) teamsOfCluster(c *Cluster, acls reading[*security.Index], shown shownSettings, f security.Filter, team string, byTeam bool) *SecurityTeamsBody {
	x, t := acls.val, c.coll.Latest().Topology
	ts := h.reg.teamsNow()
	all := c.seesAllTopics(x)
	current := topicsCurrent(c.coll.Health(), t, acls.at, c.Cfg.Collect.TopologyInterval)
	q := security.TopicRightsQuery{Topology: t != nil, Settings: shown.Settings, AllTopics: all != nil && *all && current}
	var topicTeam []string
	if t != nil {
		q.Topics, q.Internal = splitTopics(t)
		topicTeam = make([]string, len(q.Topics))
		for i, name := range q.Topics {
			topicTeam[i] = ts.Topic(name)
		}
	}
	// The filters choose the accounts drawn, never what they are given.
	if byTeam || f.Choosy() {
		kept := map[security.ACL]bool{}
		for _, id := range x.Select(f) {
			if a := x.ACL(id); !byTeam || ts.Principal(a.Principal) == team {
				kept[a] = true
			}
		}
		q.Keep = func(a security.ACL) bool { return kept[a] }
	}
	out := &SecurityTeamsBody{TeamRights: x.TeamRights(q, ts.Names(), topicTeam, ts.Principal), AllTopics: all}
	if t != nil {
		out.TopologyAt = t.At
	}
	return out
}
