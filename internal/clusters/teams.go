package clusters

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/alerts"
	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/diag"
	"koncierge/internal/security"
)

// The teams are those of the configuration: they own topics, groups and
// principals by their names, and this file gathers what each one owns on a
// cluster. The lists carry the team of each of their objects (see topicOut,
// groupOut and the security screen).

func registerTeams(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/teams", api.Reader, h.teams)
	s.Handle("GET /api/v1/clusters/{id}/teams/objects", api.Reader, h.teamObjects)
	s.Handle("GET /api/v1/teams/rule", api.Reader, h.teamRule)
	s.Handle("GET /api/v1/teams/reach", api.Reader, h.teamsReach)
}

// ruleClusters is the names that the last reading of each cluster the person sees holds, internal topics apart;
// partial says that there is a cluster they do not see.
func (h *handlers) ruleClusters(r *http.Request) (out []ruleObjects, partial bool) {
	me := h.s.User(r)
	for _, c := range h.reg.List() {
		if me.RoleOn(c.Cfg.ID) == auth.RoleNone {
			partial = true
			continue
		}
		o := ruleObjects{Cluster: c.Cfg.ID, Unread: true}
		if c.err == nil && c.coll != nil {
			if topo := c.coll.Latest().Topology; topo != nil {
				o.Unread, o.GroupsIncomplete = false, topo.GroupsIncomplete
				if !recent(c.clk.Now().UnixMilli(), topo.At) {
					o.StaleAt = topo.At
				}
				for i := range topo.Topics {
					if !topo.Topics[i].Internal {
						o.Topics = append(o.Topics, topo.Topics[i].Name)
					}
				}
				for i := range topo.Groups {
					o.Groups = append(o.Groups, topo.Groups[i].Name)
				}
			}
		}
		out = append(out, o)
	}
	return out, partial
}

// teamRule serves GET /teams/rule: what a rule that gives object (topic:<name> or group:<name>) to team would do,
// on every cluster the person sees. Nothing is written.
func (h *handlers) teamRule(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	kind, name, _ := strings.Cut(query.Get("object"), ":")
	if (kind != objTopic && kind != objGroup) || name == "" {
		h.s.Fail(w, r, api.BadRequest("object must be topic:<name> or group:<name>"))
		return
	}
	clusters, partial := h.ruleClusters(r)
	out, err := teamRuleEffects(h.reg.teamsNow(), teamObjectRef{kind, name}, query.Get("team"), query.Get("pattern"), clusters)
	if err != nil {
		h.s.Fail(w, r, api.Error(http.StatusBadRequest, "invalid_pattern", "the pattern does not compile or is longer than 500 characters"))
		return
	}
	out.Partial = partial
	api.WriteJSON(w, http.StatusOK, out)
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
	Name   string `json:"name"`
	Topics int    `json:"topics"`
	// Technical counts, among Topics, those of Kafka Streams, Connect and the like (diag.Technical).
	Technical  int `json:"technical"`
	Groups     int `json:"groups"`
	Principals int `json:"principals"`
	// The first names of each kind, by name.
	TopicNames     []string `json:"topic_names"`
	GroupNames     []string `json:"group_names"`
	PrincipalNames []string `json:"principal_names"`
	// Channels are its own, among webhook and mail, on top of the global ones.
	Channels []string `json:"channels,omitempty"`
	// What the reading says of it: size, rates, late groups, the teams it lends to and reads from.
	teamFact
	// PrincipalsWithoutACL counts the principals that no ACL names (a SCRAM account without a right); absent when the ACLs are not read.
	PrincipalsWithoutACL *int `json:"principals_without_acl,omitempty"`
}

// owned gathers the names that belong to one team.
type owned struct {
	topics, groups, principals []string
	noACL, technical           int
}

func (o *owned) out(name string) teamOut {
	sample := func(names []string) []string {
		slices.Sort(names)
		return slices.Clone(names[:min(len(names), teamSample)])
	}
	return teamOut{Name: name, Topics: len(o.topics), Technical: o.technical, Groups: len(o.groups), Principals: len(o.principals),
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

// teamReading computes the facts of the teams on a view. When what the collection holds cannot be read, the facts
// say the names alone, and the input is empty.
func (h *handlers) teamReading(ctx context.Context, c *Cluster, v *view) (teamFacts, diag.Input, diag.Levels, error) {
	in, err := c.input(ctx, v)
	lv := unmeasuredLevels(StateReading)
	if err != nil {
		c.log.Warn("teams: the collection could not be read", "cluster", c.Cfg.ID, "err", err)
		in = diag.Input{}
	} else if lv, err = c.levelsOf(ctx, v, in, nil); err != nil {
		return teamFacts{}, in, lv, err
	}
	// The sizes are not kept in the history.
	var sizes map[string]int64
	if v.Live && len(v.Topology.ReplicaSizes) > 0 {
		// A topic with a replica of no size is left out: the sums that hold it say that they are short.
		sizes = map[string]int64{}
		for n, z := range diag.TopicSizes(v.Topology) {
			if z.State != diag.SizeMissing {
				sizes[n] = z.Bytes
			}
		}
	}
	var refused map[string]string
	if v.Live && v.Snapshot.Offsets != nil {
		refused = v.Snapshot.Offsets.GroupErrors
	}
	in.Lags = teamLags(in.Lags, v)
	facts := teamFactsOf(h.reg.teamsNow(), v.Topology, in, refused, sizes, lv, v.Live)
	in.Lags = withoutRefused(in.Lags, refused) // for what else is said of the rows
	return facts, in, lv, nil
}

// fourDigits is a rate as the objects of /teams give it.
func fourDigits(v *float64) *float64 {
	if v == nil {
		return nil
	}
	r, err := strconv.ParseFloat(strconv.FormatFloat(*v, 'g', 4, 64), 64)
	if err != nil {
		return v
	}
	return &r
}

// roundRates rounds the rates of the objects in place.
func (f *teamFacts) roundRates() {
	for i := range f.Topics {
		f.Topics[i].Rate = fourDigits(f.Topics[i].Rate)
	}
	for i := range f.Groups {
		g := &f.Groups[i]
		g.Rate = fourDigits(g.Rate)
		for j := range g.Reads {
			g.Reads[j].Rate = fourDigits(g.Reads[j].Rate)
		}
	}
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
	declared := c.declaredTopics()
	var names []string // the topics that count, for the flow
	for i := range v.Topology.Topics {
		if tp := &v.Topology.Topics[i]; !tp.Internal {
			names = append(names, tp.Name)
			o := by[teams.Topic(tp.Name)]
			o.topics = append(o.topics, tp.Name)
			if diag.Technical(tp, declared) {
				o.technical++
			}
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
	facts, in, _, err := h.teamReading(r.Context(), c, v)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	summary := facts.Summary
	if acls.usable() {
		n, attached := len(principals), len(principals)-len(by[""].principals)
		summary.Principals, summary.PrincipalsAttached = &n, &attached
	}
	var channels []string
	if h.reg.alerts != nil {
		channels = h.reg.alerts.Channels()
	}
	items := make([]teamOut, 0, len(by))
	for i, name := range teams.Names() {
		t := out(by[name], name)
		t.teamFact = facts.Teams[i]
		for _, kind := range []string{alerts.ChannelWebhook, alerts.ChannelMail} {
			if slices.Contains(channels, alerts.TeamChannel(name, kind)) {
				t.Channels = append(t.Channels, kind)
			}
		}
		if len(t.Channels) == 0 {
			summary.NoChannel++
		}
		items = append(items, t)
	}
	none := out(by[""], "")
	none.teamFact = facts.None
	// The flow comes from the rates the collection holds, at the date of the view like the counts.
	flowState, flow := "no_rates", teamsFlow(teams, names, in.Lags, in.Rates, in.RateUnknown)
	if flow != nil {
		flowState = "ok"
	}
	// The objects are many: only when asked for.
	var topics, groups any
	if api.BoolParam(r, "objects", false) {
		facts.roundRates()
		topics, groups = facts.Topics, facts.Groups
	}
	api.WriteJSON(w, http.StatusOK, struct {
		At   int64 `json:"at"`
		Live bool  `json:"live"`
		// Items are the teams, in the order of the configuration; None is what no team owns.
		Items   []teamOut   `json:"items"`
		None    teamOut     `json:"none"`
		Summary teamSummary `json:"summary"`
		// Principals says how the ACLs were read: ok, or what stopped it.
		Principals security.State `json:"principals"`
		// Flow is S-8, the teams then what no team owns; FlowState is ok, or no_rates when the rates are not known.
		Flow      []teamFlow `json:"flow"`
		FlowState string     `json:"flow_state"`
		Topics    any        `json:"topics,omitempty"`
		Groups    any        `json:"groups,omitempty"`
		// ReadsUnknown is absent when every consumer group was read.
		ReadsUnknown bool `json:"reads_unknown,omitempty"`
	}{v.At, v.Live, items, none, summary, security.StateOf(acls.err), flow, flowState, topics, groups, facts.ReadsUnknown})
}

// teamLags is nil when the rows say nothing: live, with no reading of the offsets yet or no coordinator answering.
func teamLags(lags []diag.GroupLag, v *view) []diag.GroupLag {
	if v.Live && (v.Snapshot.Offsets == nil || commitsUnread(v.Snapshot.Offsets)) {
		return nil
	}
	return lags
}
