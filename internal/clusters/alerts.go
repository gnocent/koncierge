package clusters

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// alertDelay is the worst a notification can take: how long a problem must hold, how often it is looked for, how
// often the queue is read.
type alertDelay struct {
	HoldMs  int64 `json:"hold_ms"`
	WatchMs int64 `json:"watch_ms"`
	SendMs  int64 `json:"send_ms"`
	// Rule names the rule that holds longer than the minimal duration; absent when that one is the longest.
	Rule string `json:"rule,omitempty"`
}

// worstDelay is the delay of what takes the longest to be told: the minimal duration of the alerts, or the duration of a
// rule followed on one of the clusters, to which that one is not added.
func (h *handlers) worstDelay(minDuration time.Duration, clusters []string) *alertDelay {
	d := &alertDelay{HoldMs: minDuration.Milliseconds(), WatchMs: alertEvery.Milliseconds(), SendMs: alerts.PollEvery.Milliseconds()}
	for _, id := range clusters {
		c, ok := h.reg.Get(id)
		if !ok {
			continue
		}
		set := c.rules.Load()
		if set == nil {
			continue
		}
		for _, rule := range set.rules {
			if ms := rule.For.Milliseconds(); ms > d.HoldMs {
				d.HoldMs, d.Rule = ms, rule.Name
			}
		}
	}
	return d
}

// channelTeam is a team as the screen of the channels shows it: its own channels and what it owns on a cluster.
type channelTeam struct {
	Name string `json:"name"`
	// Topics (the internal ones apart) and Groups are absent while the collection has not read them.
	Topics   *int     `json:"topics,omitempty"`
	Groups   *int     `json:"groups,omitempty"`
	Channels []string `json:"channels,omitempty"`
}

// channelTeams reads the collection alone, never the cluster: the list is read again every few seconds.
func (h *handlers) channelTeams(cluster string, channels []string) []channelTeam {
	teams := h.reg.teamsNow()
	names := teams.Names()
	out := make([]channelTeam, len(names))
	for i, name := range names {
		out[i].Name = name
		for _, kind := range []string{alerts.ChannelWebhook, alerts.ChannelMail} {
			if slices.Contains(channels, alerts.TeamChannel(name, kind)) {
				out[i].Channels = append(out[i].Channels, kind)
			}
		}
	}
	c, ok := h.reg.Get(cluster)
	if !ok || c.coll == nil {
		return out
	}
	topo := c.coll.Latest().Topology
	if topo == nil {
		return out
	}
	topics, groups := map[string]int{}, map[string]int{}
	for i := range topo.Topics {
		if !topo.Topics[i].Internal {
			topics[teams.Topic(topo.Topics[i].Name)]++
		}
	}
	for i := range topo.Groups {
		groups[teams.Group(topo.Groups[i].Name)]++
	}
	for i, name := range names {
		n := topics[name]
		out[i].Topics = &n
		if !topo.GroupsIncomplete {
			g := groups[name]
			out[i].Groups = &g
		}
	}
	return out
}

// maxSilence bounds a silence: one that is forgotten must end.
const maxSilence = 30 * 24 * 60

// registerAlerts adds the routes of the alerts. The silences serve every
// cluster: their handlers check the role of the caller on the one they name.
func registerAlerts(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/alerts", api.Reader, h.alerts)
	s.Handle("GET /api/v1/alerts/history", api.Reader, h.alertHistory)
	s.Handle("GET /api/v1/alerts/episodes/{episode}", api.Reader, h.alertEpisode)
	s.Handle("POST /api/v1/alerts/episodes/{episode}/seen", api.Reader, h.alertSeen)
	s.Handle("POST /api/v1/alerts/seen", api.Reader, h.alertsSeen)
	s.Handle("POST /api/v1/alerts/take", api.OperatorAnywhere, h.alertTake)
	s.Handle("POST /api/v1/alerts/channels/test", api.OperatorAnywhere, h.channelTest)
	s.Handle("POST /api/v1/alerts/channels/preview", api.Super, h.channelPreview)
	s.Handle("POST /api/v1/alerts/silences", api.OperatorAnywhere, h.silenceAdd)
	s.Handle("DELETE /api/v1/alerts/silences/{silence}", api.OperatorAnywhere, h.silenceDelete)
}

// visible says whether the caller of r has a role on the cluster, which
// exists. Whoever has none is told what is told of a cluster that does not exist.
func (h *handlers) visible(r *http.Request, id string) bool {
	_, ok := h.reg.Get(id)
	return ok && h.s.User(r).RoleOn(id) != auth.RoleNone
}

// operates checks that the caller of r is an operator of the cluster, which it
// sees (see visible): a reader of it is refused.
func (h *handlers) operates(w http.ResponseWriter, r *http.Request, id string) bool {
	if h.s.User(r).RoleOn(id) != auth.RoleOperator {
		h.s.DeniedOn(r, id, "operator")
		api.WriteError(w, http.StatusForbidden, "forbidden", "operator role required")
		return false
	}
	return true
}

// alerts lists what is followed, of one cluster or of all those that the caller
// has a role on: the alerts (each with its episode: who saw it, who takes it, what
// the channels received), the silences, the channels that would carry a notification
// and the time a problem lasts before it is an alert.
func (h *handlers) alerts(w http.ResponseWriter, r *http.Request) {
	cluster := r.URL.Query().Get("cluster")
	if cluster != "" && !h.visible(r, cluster) {
		h.s.Fail(w, r, api.NotFound("unknown cluster"))
		return
	}
	on, err := askedOn(r)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	st := h.s.Store()
	ctx := r.Context()
	items, err := st.Alerts(ctx, cluster)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	now := h.reg.clk.Now().UnixMilli()
	silences, err := st.Silences(ctx, cluster, now)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	me := h.s.User(r)
	if cluster == "" {
		items = keep(items, func(a store.Alert) bool { return me.RoleOn(a.Cluster) != auth.RoleNone })
		silences = keep(silences, func(v store.Silence) bool { return me.RoleOn(v.Cluster) != auth.RoleNone })
	}
	open, err := st.OpenEpisodes(ctx, h.visibleClusters(r, cluster))
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	views, err := h.episodeViews(ctx, open, false)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	byAlert := make(map[string]*alertEpisodeOut, len(views))
	for i := range views {
		byAlert[views[i].Cluster+"/"+views[i].Alert] = &views[i]
	}
	out := make([]alertView, len(items))
	places := h.ofTheirPlaces(ctx, on)
	for i, a := range items {
		out[i] = alertView{Alert: a, Worse: a.Worse, Episode: byAlert[a.Cluster+"/"+a.ID]}
		if cover, ok := alerts.CoveredBy(silencesOf(silences, a.Cluster), a.Kind, a.Subject, a.Items, a.Total); ok {
			out[i].Silenced, out[i].Silence = true, &cover
		}
		c, ok := h.reg.Get(a.Cluster)
		if !ok {
			c = &Cluster{} // a cluster that left the configuration: its rules are not known
		}
		out[i].ProblemSince = c.problemSince(a)
		out[i].Measures = firstMeasures(c.measuresOf(a.ID))
		out[i].Object = objectOf(c, store.Episode{Kind: a.Kind, Subject: a.Subject, Items: a.Items, Total: a.Total})
		out[i].About = h.aboutWhich(a.Cluster, a.ID, a.Kind, a.Subject, &out[i].Object, a.Items, a.Gone == 0, on, places(a.Cluster))
		if eng := h.reg.alerts; eng != nil {
			if x, ok := eng.ExpectedBy(a.Cluster, a.ID); ok {
				out[i].Expected = &x
			}
		}
	}
	withLinks(out)
	follows, err := h.follows(ctx, h.visibleClusters(r, cluster), open)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	for i := range out {
		if e := out[i].Episode; e != nil {
			out[i].Follows = follows[e.ID]
		}
	}
	for i := range out {
		if l := out[i].LinkOut; l != nil && l.Ended && l.RootEpisode > 0 {
			if ep, err := h.s.Store().EpisodeByID(ctx, l.RootEpisode); err == nil {
				l.RootEnded = ep.Closed
			}
		}
	}
	live := map[string]*lagAlert{} // the lag problems of each cluster, read once
	for i, a := range items {
		if !isLagKind(a.Kind) {
			continue
		}
		l, seen := live[a.Cluster]
		if !seen {
			if c, ok := h.reg.Get(a.Cluster); ok {
				l = c.lagAlertOf()
			}
			live[a.Cluster] = l
		}
		out[i].Lag = l.objects(a.Kind, a.Items)
	}
	channels := []string{}
	var minDuration time.Duration
	var publicURL string
	settings := []channelSetting{}
	var delay *alertDelay
	if eng := h.reg.alerts; eng != nil {
		channels = eng.Channels()
		minDuration, publicURL = eng.MinDuration(), eng.PublicURL()
		delay = h.worstDelay(minDuration, h.visibleClusters(r, cluster))
		var err error
		if settings, err = h.channelSettings(r.Context(), eng, h.visibleClusters(r, cluster), h.s.User(r).Super); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	var teams []channelTeam
	if cluster != "" && me.RoleOn(cluster) != auth.RoleNone {
		teams = h.channelTeams(cluster, channels)
	}
	var summary *alertsNow
	if cluster != "" {
		if summary, err = h.alertsSummary(ctx, cluster, me.Name, out, views, on); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Summary         *alertsNow       `json:"summary,omitempty"`
		Items           []alertView      `json:"items"`
		Silences        []store.Silence  `json:"silences"`
		Channels        []string         `json:"channels"`
		MinDurationMs   int64            `json:"min_duration_ms"`
		ChannelSettings []channelSetting `json:"channel_settings"`
		PublicURL       string           `json:"public_url"`
		Delay           *alertDelay      `json:"delay,omitempty"`
		Teams           []channelTeam    `json:"teams,omitempty"`
	}{summary, out, silences, channels, minDuration.Milliseconds(), settings, publicURL, delay, teams})
}

// followed reads the roots that are followed, of one cluster, and gives the cluster: an empty one when it has left
// the configuration.
func (h *handlers) followed(ctx context.Context, cluster string, follows []*followsOut) (*Cluster, []store.Episode, error) {
	var ids []int64
	for _, f := range follows {
		if f != nil && !slices.Contains(ids, f.Episode) {
			ids = append(ids, f.Episode)
		}
	}
	c, ok := h.reg.Get(cluster)
	if !ok {
		c = &Cluster{}
	}
	if len(ids) == 0 {
		return c, nil, nil
	}
	roots, err := h.s.Store().RootEpisodes(ctx, []string{cluster}, ids, nil, 0, 0)
	return c, roots, err
}

// alertsSummary reads what summarizeNow asks for beside the list: the roots followed and the last readings. With objects
// asked for (on), the summary is that of the alerts about them.
func (h *handlers) alertsSummary(ctx context.Context, cluster, me string, all []alertView, open []alertEpisodeOut, on []alerts.On) (*alertsNow, error) {
	list := all
	if len(on) > 0 {
		list = slices.DeleteFunc(slices.Clone(all), func(a alertView) bool { return len(a.About) == 0 })
		open = slices.DeleteFunc(slices.Clone(open), func(v alertEpisodeOut) bool {
			return !slices.ContainsFunc(list, func(a alertView) bool { return a.Episode != nil && a.Episode.ID == v.ID })
		})
	}
	follows := make([]*followsOut, len(list))
	for i := range list {
		follows[i] = list[i].Follows
	}
	c, roots, err := h.followed(ctx, cluster, follows)
	if err != nil {
		return nil, err
	}
	var reads lastReads
	if m := c.fleetNow(); m != nil {
		reads.all = m.LastContact
	}
	if c.coll != nil {
		if o := c.coll.Latest().Offsets; o != nil {
			reads.groups = o.At
		}
	}
	s := summarizeNow(c, list, open, me, roots, reads)
	if len(on) > 0 {
		s.Frozen = summarizeNow(c, all, nil, me, nil, reads).Frozen // a cluster no longer read is so for every object
	}
	return s, nil
}

// shownMeasures bounds the figures that an alert gives, and that its episode keeps.
const shownMeasures = 5

func firstMeasures(m []NamedMeasure) []NamedMeasure { return m[:min(len(m), shownMeasures)] }

// silencesOf keeps the silences of a cluster.
func silencesOf(all []store.Silence, cluster string) []store.Silence {
	var out []store.Silence
	for _, v := range all {
		if v.Cluster == cluster {
			out = append(out, v)
		}
	}
	return out
}

// alertView is an alert of the list: what the alert holds, and its episode.
type alertView struct {
	store.Alert
	// Worse is since when the alert shows more than what was told (0: it does not).
	Worse int64 `json:"worse,omitempty"`
	// Silenced says that a silence covers it: nothing is sent, the page shows it.
	Silenced bool `json:"silenced,omitempty"`
	// Silence is what covers it, until when; left out when nothing does.
	Silence *alerts.Cover `json:"silence,omitempty"`
	Object  alertObject   `json:"object"`
	// Measures is what its objects measure now, the worst first; left out when nothing is measured.
	Measures []NamedMeasure `json:"measures,omitempty"`
	// Expected names the operation declared on the cluster that expects this alert: nothing is sent for it, the page shows it (v31, F2).
	Expected *alerts.Expectation `json:"expected,omitempty"`
	Episode  *alertEpisodeOut    `json:"episode,omitempty"`
	// About says which of the objects asked for (on) the alert is about.
	About []string `json:"about,omitempty"`
	// ProblemSince is when the problem began when that is older than the alert (a rule created on a problem already there, a lag
	// that rose before the rule concluded); left out when the alert opened with the problem or when no earlier start is known.
	ProblemSince int64 `json:"problem_since,omitempty"`
	// Follows is the root that the episode follows; left out when no cause is known.
	Follows *followsOut `json:"follows,omitempty"`
	// Link says which root alert this one is linked to and what it was held back from; Linked, on a root, the alerts linked to it.
	// Both are left out when there is no link: the answer is then what it was.
	LinkOut *alertLinkOut    `json:"link,omitempty"`
	Linked  []alertLinkedOut `json:"linked,omitempty"`
	// RootOut, on a root that has alerts linked to it: its brokers, the window of the links and the channels its start was queued on.
	RootOut *alertRootOut `json:"root_info,omitempty"`
	// Lag, for an alert of the lag (growing_lag, stopped_with_lag, retention_risk): what the live problem says of each group it
	// names, the slope, the time to empty and what coincides with the rise (lagAlertOf). Left out when the cluster says nothing.
	Lag []alertLagObject `json:"lag,omitempty"`
}

// followsOut says which root an alert follows and how: alerts.HowEstablished or alerts.HowTime.
type followsOut struct {
	Episode int64  `json:"episode"`
	How     string `json:"how"`
}

// follows gives, by episode, the root that each of eps follows. The roots are read whether they are over or not.
func (h *handlers) follows(ctx context.Context, clusters []string, eps []store.Episode) (map[int64]*followsOut, error) {
	out := map[int64]*followsOut{}
	if len(eps) == 0 {
		return out, nil
	}
	oldest, newest := eps[0].Opened, eps[0].Opened
	var named []int64
	for _, e := range eps {
		oldest, newest = min(oldest, e.Opened), max(newest, e.Opened)
		if e.Root != 0 {
			named = append(named, e.Root)
		}
	}
	// The window of a root, seen from what follows it: LinkWindow goes from the root to the alert, this goes back.
	before, after := alerts.LinkWindow(0)
	roots, err := h.s.Store().RootEpisodes(ctx, clusters, named, alerts.RootKinds, oldest-after, newest-before)
	if err != nil {
		return nil, err
	}
	for _, e := range eps {
		if id, how := alerts.Follow(e, roots); how != "" {
			out[e.ID] = &followsOut{id, how}
		}
	}
	return out, nil
}

// alertLinkOut is the link of a linked alert: its root (the alert it coincides with, not the cause), the objects that touch it, and
// the channels it was held back from. Ended says that the root is gone.
type alertLinkOut struct {
	Root        string   `json:"root"`
	RootEpisode int64    `json:"root_episode"`
	RootKind    string   `json:"root_kind"`
	RootSubject string   `json:"root_subject,omitempty"`
	Touch       int      `json:"touch"`
	Of          int      `json:"of"`
	Held        []string `json:"held"`
	HeldMore    []string `json:"held_more"`
	Ended       bool     `json:"ended"`
	// RootEnded is when the episode of the root closed (ms), for a root that is over; 0 when it is not known.
	RootEnded int64 `json:"root_ended,omitempty"`
}

// alertRootOut is what a root says of its links: the brokers it concerns, the window (ms) in which an alert that opens or grows is
// linked to it (from the first root of its succession), and the channels where its start was queued.
type alertRootOut struct {
	Brokers  []int32  `json:"brokers"`
	From     int64    `json:"from"`
	To       int64    `json:"to"`
	Channels []string `json:"channels"`
}

// alertLinkedOut is an alert linked to a root, as the root says it.
type alertLinkedOut struct {
	Alert   string   `json:"alert"`
	Episode int64    `json:"episode,omitempty"`
	Kind    string   `json:"kind"`
	Subject string   `json:"subject,omitempty"`
	Touch   int      `json:"touch"`
	Of      int      `json:"of"`
	Held    []string `json:"held"`
	Taken   bool     `json:"taken"`
}

// withLinks fills Link and Linked of the alerts of a list, from the links that the engine wrote (no query).
func withLinks(out []alertView) {
	at := make(map[string]int, len(out))
	for i := range out {
		at[out[i].Cluster+"/"+out[i].ID] = i
	}
	nonNil := func(l []string) []string {
		if l == nil {
			return []string{}
		}
		return l
	}
	for i := range out {
		a := &out[i]
		if a.Link.Root == "" {
			continue
		}
		l := &alertLinkOut{Root: a.Link.Root, RootEpisode: a.Link.Episode, Touch: a.Link.Touch, Of: a.Link.Of,
			Held: nonNil(a.Link.Held), HeldMore: nonNil(a.Link.HeldMore)}
		l.RootKind, l.RootSubject, _ = strings.Cut(a.Link.Root, ":")
		j, ok := at[a.Cluster+"/"+a.Link.Root]
		if !ok || out[j].Gone != 0 {
			l.Ended = true
		}
		if ok && out[j].Episode != nil && out[j].Episode.ID != a.Link.Episode { // the root is back in another episode: the first one is over
			l.Ended, ok = true, false
		}
		if ok {
			l.RootKind, l.RootSubject = out[j].Kind, out[j].Subject
			if out[j].RootOut == nil {
				from, to := alerts.LinkWindow(out[j].Link.Opened)
				out[j].RootOut = &alertRootOut{Brokers: slices.Clone(out[j].Link.Brokers), From: from, To: to, Channels: nonNil(slices.Clone(out[j].Link.Channels))}
				if out[j].RootOut.Brokers == nil {
					out[j].RootOut.Brokers = []int32{}
				}
			}
			out[j].Linked = append(out[j].Linked, alertLinkedOut{Alert: a.ID, Kind: a.Kind, Subject: a.Subject, Touch: a.Link.Touch, Of: a.Link.Of,
				Held: nonNil(a.Link.Held), Taken: a.Episode != nil && a.Episode.Taken != nil, Episode: episodeOf(a)})
		}
		a.LinkOut = l
	}
}

func episodeOf(a *alertView) int64 {
	if a.Episode == nil {
		return 0
	}
	return a.Episode.ID
}

// keep filters a list in place.
func keep[T any](list []T, ok func(T) bool) []T {
	out := list[:0]
	for _, v := range list {
		if ok(v) {
			out = append(out, v)
		}
	}
	return out
}

func (h *handlers) silenceAdd(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Cluster string `json:"cluster"`
		Object  string `json:"object"`
		Minutes int    `json:"minutes"`
		Reason  string `json:"reason"`
	}
	if err := api.DecodeJSON(r, &body); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if !h.visible(r, body.Cluster) {
		h.s.Fail(w, r, api.NotFound("unknown cluster"))
		return
	}
	if !h.operates(w, r, body.Cluster) {
		return
	}
	if body.Minutes < 1 || body.Minutes > maxSilence {
		h.s.Fail(w, r, api.BadRequest("a silence lasts from a minute to 30 days"))
		return
	}
	object, reason := strings.TrimSpace(body.Object), strings.TrimSpace(body.Reason)
	until := h.reg.clk.Now().UnixMilli() + int64(body.Minutes)*60_000
	id, err := h.s.Store().AddSilence(r.Context(), store.Silence{Cluster: body.Cluster, Object: object, Until: until, Author: h.s.User(r).Name, Reason: reason})
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	h.s.Audit(r, "alert.silence", body.Cluster+"/"+object, map[string]any{"until": until, "reason": reason})
	api.WriteJSON(w, http.StatusCreated, struct {
		ID    int64 `json:"id"`
		Until int64 `json:"until"`
	}{id, until})
}

func (h *handlers) silenceDelete(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("silence"), 10, 64)
	if err != nil {
		h.s.Fail(w, r, api.BadRequest("a silence is a number"))
		return
	}
	fail := func(err error) {
		if errors.Is(err, store.ErrNotFound) {
			err = api.NotFound("unknown silence")
		}
		h.s.Fail(w, r, err)
	}
	cluster, err := h.s.Store().SilenceCluster(r.Context(), id)
	if err == nil && h.s.User(r).RoleOn(cluster) == auth.RoleNone {
		err = store.ErrNotFound // a silence of a cluster that the caller does not see is as good as gone
	}
	if err != nil {
		fail(err)
		return
	}
	if !h.operates(w, r, cluster) {
		return
	}
	if err := h.s.Store().LiftSilence(r.Context(), id); err != nil {
		fail(err)
		return
	}
	// Under the cluster of the silence, as every entry that is about one is: the
	// journal keeps it from whoever has no role on that cluster.
	h.s.Audit(r, "alert.unsilence", cluster+"/"+strconv.FormatInt(id, 10), nil)
	w.WriteHeader(http.StatusNoContent)
}
