package clusters

import (
	"context"
	"net/http"
	"slices"

	"koncierge/internal/alerts"
	"koncierge/internal/api"
	"koncierge/internal/security"
)

// The teams are those of the configuration: they own topics, groups and
// principals by their names, and this file gathers what each one owns on a
// cluster. The lists carry the team of each of their objects (see topicOut,
// groupOut and the security screen).

func registerTeams(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/teams", api.Reader, h.teams)
	s.Handle("GET /api/v1/clusters/{id}/teams/objects", api.Reader, h.teamObjects)
}

// teamParam reads ?team=: the name of a team, or - for what no team owns. The
// bool is false when the parameter is not there.
func teamParam(r *http.Request) (string, bool) {
	switch v := r.URL.Query().Get("team"); v {
	case "":
		return "", false
	case "-":
		return "", true
	default:
		return v, true
	}
}

// teamSample bounds the names that a team lists for each kind of object; the
// counts are whole, and the lists of the screens filter by team.
const teamSample = 20

// teamOut is what a team owns on a cluster.
type teamOut struct {
	// Name is empty for what no team owns.
	Name       string `json:"name"`
	Topics     int    `json:"topics"`
	Groups     int    `json:"groups"`
	Principals int    `json:"principals"`
	// The first names of each kind, by name.
	TopicNames     []string `json:"topic_names"`
	GroupNames     []string `json:"group_names"`
	PrincipalNames []string `json:"principal_names"`
	// Channels are its own, among webhook and mail, on top of the global ones.
	Channels []string `json:"channels,omitempty"`
	// Rate is what is written to its topics, in msg/s; absent when the rates are not known.
	Rate *float64 `json:"rate,omitempty"`
	// PrincipalsWithoutACL counts the principals that no ACL names (a SCRAM account without a right); absent when the ACLs are not read.
	PrincipalsWithoutACL *int `json:"principals_without_acl,omitempty"`
}

// owned gathers the names that belong to one team.
type owned struct {
	topics, groups, principals []string
	noACL                      int
}

func (o *owned) out(name string) teamOut {
	sample := func(names []string) []string {
		slices.Sort(names)
		return slices.Clone(names[:min(len(names), teamSample)])
	}
	return teamOut{Name: name, Topics: len(o.topics), Groups: len(o.groups), Principals: len(o.principals),
		TopicNames: sample(o.topics), GroupNames: sample(o.groups), PrincipalNames: sample(o.principals)}
}

// principalSet is the principals that ACLs name and the SCRAM accounts: when the ACLs cannot be read, the accounts alone.
func principalSet(acls reading[*security.Index], users reading[[]security.SCRAMUser]) map[string]bool {
	principals := map[string]bool{}
	if acls.usable() {
		for _, p := range acls.val.Principals() {
			principals[p] = true
		}
	}
	for _, u := range users.val {
		principals[security.Principal(u.Name)] = true
	}
	return principals
}

// teams lists what each team owns on a cluster, the topics (not the internal
// ones) and the groups as of the date asked, the principals as they are now,
// then what no team owns.
func (h *handlers) teams(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	teams := h.reg.teamsNow()
	by := map[string]*owned{"": {}}
	for _, name := range teams.Names() {
		by[name] = &owned{}
	}
	var names []string // the topics that count, for the flow
	for i := range v.Topology.Topics {
		if tp := &v.Topology.Topics[i]; !tp.Internal {
			names = append(names, tp.Name)
			o := by[teams.Topic(tp.Name)]
			o.topics = append(o.topics, tp.Name)
		}
	}
	for i := range v.Topology.Groups {
		g := v.Topology.Groups[i].Name
		o := by[teams.Group(g)]
		o.groups = append(o.groups, g)
	}
	// The principals are the ones that ACLs name and the SCRAM accounts: when the
	// ACLs cannot be read, the accounts alone, and the state says so.
	ctx, cancel := context.WithTimeout(r.Context(), readBudget)
	defer cancel()
	acls, users := c.readACLs(ctx), c.readUsers(ctx)
	principals := principalSet(acls, users)
	for p := range principals {
		o := by[teams.Principal(p)]
		o.principals = append(o.principals, p)
		if acls.usable() && acls.val.CountOf(p) == 0 {
			o.noACL++
		}
	}
	// out gives the team as served; the principals without ACL are said only when the ACLs were read.
	out := func(o *owned, name string) teamOut {
		t := o.out(name)
		if acls.usable() {
			n := o.noACL
			t.PrincipalsWithoutACL = &n
		}
		return t
	}
	var channels []string
	if h.reg.alerts != nil {
		channels = h.reg.alerts.Channels()
	}
	items := make([]teamOut, 0, len(by))
	for _, name := range teams.Names() {
		t := out(by[name], name)
		for _, kind := range []string{alerts.ChannelWebhook, alerts.ChannelMail} {
			if slices.Contains(channels, alerts.TeamChannel(name, kind)) {
				t.Channels = append(t.Channels, kind)
			}
		}
		items = append(items, t)
	}
	none := out(by[""], "")
	// The flow comes from the rates the collection holds, at the date of the view like the counts.
	flowState, flow := "no_rates", []teamFlow(nil)
	if in, err := c.input(ctx, v); err == nil {
		if flow = teamsFlow(teams, names, in.Lags, in.Rates); flow != nil {
			flowState = "ok"
			for i := range items {
				items[i].Rate = &flow[i].Written
			}
			none.Rate = &flow[len(flow)-1].Written
		}
	}
	api.WriteJSON(w, http.StatusOK, struct {
		At   int64 `json:"at"`
		Live bool  `json:"live"`
		// Items are the teams, in the order of the configuration; None is what no team owns.
		Items []teamOut `json:"items"`
		None  teamOut   `json:"none"`
		// Principals says how the ACLs were read: ok, or what stopped it.
		Principals security.State `json:"principals"`
		// Flow is S-8, the teams then what no team owns; FlowState is ok, or no_rates when the rates are not known.
		Flow      []teamFlow `json:"flow"`
		FlowState string     `json:"flow_state"`
	}{v.At, v.Live, items, none, security.StateOf(acls.err), flow, flowState})
}
