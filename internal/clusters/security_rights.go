package clusters

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/security"
	"koncierge/internal/source"
)

// SecurityRightsBody is what the ACLs make of a cluster: absent when they are not read.
// Exported so that the embedded pointer can be decoded.
type SecurityRightsBody struct {
	Topology     bool                `json:"topology"`
	Rows         []security.TopicRow `json:"rows"`
	RowsMore     *security.MoreRows  `json:"rows_more,omitempty"`
	Accounts     []security.Account  `json:"accounts"`
	AccountsMore int                 `json:"accounts_more,omitempty"`
	// Everyone is what User:* is given, absent when no ACL names it.
	Everyone *security.Account `json:"everyone,omitempty"`
	Beyond   security.Beyond   `json:"beyond"`
	Summary  security.Summary  `json:"summary"`
	// AllTopics says that no topic is hidden from Koncierge, null when its account is not known.
	AllTopics *bool `json:"all_topics"`
	// Declared is what the super users and the default owe to a declaration, absent when nothing is.
	Declared *declared `json:"declared,omitempty"`
	// DeclaredUnread says that there may be a declaration, which the base did not give.
	DeclaredUnread bool `json:"declared_unread,omitempty"`
	// TopologyAt dates the topics counted (Unix ms), absent when they are not read.
	TopologyAt int64 `json:"topology_at,omitempty"`
}

type rightsOut struct {
	readState
	*SecurityRightsBody
}

// seesAllTopics says whether Kafka hides no topic from Koncierge: it is told only those it may describe. Nil when the account it signs
// in as cannot be told. It reads by itself what the brokers told of the super users: a declaration proves nothing here.
func (c *Cluster) seesAllTopics(x *security.Index) *bool {
	told, _ := toldSettings(c.coll.Latest().Topology)
	return c.describesAllTopics(x, told)
}

func (c *Cluster) describesAllTopics(x *security.Index, s security.Settings) *bool {
	all := true
	if c.Cfg.Sim != "" {
		return &all
	}
	p := c.principal()
	if p == "" {
		return nil
	}
	if su := s.SuperUser(p); su != nil && *su {
		return &all
	}
	v := x.Authorize(p, "", security.Topic, security.Wildcard, security.Describe, s)
	all = v.Result == security.Allowed && v.Reason == security.ReasonACL &&
		!slices.ContainsFunc(x.Select(security.Filter{Types: []security.ResourceType{security.Topic}, Permission: security.Deny}), func(id int32) bool {
			a := x.ACL(id)
			return (a.Principal == p || a.Principal == security.WildcardPrincipal) && (a.Operation == security.Describe || a.Operation == security.All)
		})
	return &all
}

// topicsCurrent says whether the topics of the last collection can tell that a name has none: the collection came, and no more than
// a period of it (and the time it takes) before the ACLs were read.
func topicsCurrent(hl collector.Health, t *source.Topology, aclsAt time.Time, every time.Duration) bool {
	every += time.Duration(hl.TopologyDuration) * time.Millisecond
	return t != nil && hl.LastTopologyOK && aclsAt.Sub(time.UnixMilli(t.At)) <= every
}

// splitTopics splits the topics of a reading: those that the screens count, sorted, and the internal ones.
func splitTopics(t *source.Topology) (topics, internal []string) {
	for i := range t.Topics {
		if t.Topics[i].Internal {
			internal = append(internal, t.Topics[i].Name)
		} else {
			topics = append(topics, t.Topics[i].Name)
		}
	}
	slices.Sort(topics)
	return topics, internal
}

// rowParam reads <param>=<literal|prefixed>:<name>.
func rowParam(r *http.Request, param string) (*security.RowKey, error) {
	v := r.URL.Query().Get(param)
	if v == "" {
		return nil, nil
	}
	pattern, name, _ := strings.Cut(v, ":")
	p := security.Pattern(pattern)
	if (p != security.Literal && p != security.Prefixed) || name == "" {
		return nil, api.BadRequest("invalid " + param + "=" + v + " (expected literal:<name> or prefixed:<name>)")
	}
	return &security.RowKey{Pattern: p, Name: name}, nil
}

func (h *handlers) securityRights(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	f, err := aclFilter(r)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	row, err := rowParam(r, "row")
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	team, byTeam := teamParam(r)
	ctx, cancel := context.WithTimeout(r.Context(), readBudget)
	defer cancel()
	acls := c.readACLs(ctx)
	out := rightsOut{readState: stateOf(acls.err, acls.at)}
	if acls.usable() {
		shown, _ := c.shownSettings(r.Context(), h.s.Store())
		out.SecurityRightsBody = h.rightsOfCluster(ctx, c, acls, shown, f, row, team, byTeam)
	}
	api.WriteJSON(w, http.StatusOK, out)
}

func (h *handlers) rightsOfCluster(ctx context.Context, c *Cluster, acls reading[*security.Index], shown shownSettings, f security.Filter, row *security.RowKey, team string, byTeam bool) *SecurityRightsBody {
	x, t := acls.val, c.coll.Latest().Topology
	settings := shown.Settings
	all := c.seesAllTopics(x)
	current := topicsCurrent(c.coll.Health(), t, acls.at, c.Cfg.Collect.TopologyInterval)
	q := security.TopicRightsQuery{Topology: t != nil, Settings: settings, AllTopics: all != nil && *all && current, Row: row}
	if t != nil {
		q.Topics, q.Internal = splitTopics(t)
	}
	// The filters choose what is listed, the rights are always those of every ACL.
	filtered := byTeam || f.Choosy()
	if filtered {
		kept := map[security.ACL]bool{}
		for _, id := range x.Select(f) {
			if a := x.ACL(id); !byTeam || h.reg.teamsNow().Principal(a.Principal) == team {
				kept[a] = true
			}
		}
		q.Keep = func(a security.ACL) bool { return kept[a] }
	}
	users := c.readUsers(ctx)
	asked := security.AccountRightsQuery{TopicRightsQuery: q, Users: users.val, UsersRead: users.usable()}
	accounts := x.AccountRights(asked)
	rights := x.TopicRights(q)
	out := &SecurityRightsBody{Declared: shown.Declared, DeclaredUnread: shown.DeclaredUnread, Topology: rights.Topology, Rows: rights.Rows, RowsMore: rights.RowsMore, AllTopics: all}
	if t != nil {
		out.TopologyAt = t.At
	}
	out.Accounts, out.AccountsMore = security.ShownAccounts(accounts, filtered)
	out.Everyone = x.EveryoneRights(asked)
	out.Beyond, out.Summary = x.RightsSummary(q, rights, accounts)
	return out
}
