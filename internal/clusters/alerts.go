package clusters

import (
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
	for i, a := range items {
		out[i] = alertView{Alert: a, Worse: a.Worse, Episode: byAlert[a.Cluster+"/"+a.ID],
			Silenced: alerts.Silenced(silencesOf(silences, a.Cluster), a.Kind, a.Subject, a.Items, a.Total)}
		if eng := h.reg.alerts; eng != nil {
			if x, ok := eng.ExpectedBy(a.Cluster, a.ID); ok {
				out[i].Expected = &x
			}
		}
	}
	withLinks(out)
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
	if eng := h.reg.alerts; eng != nil {
		channels = eng.Channels()
		minDuration, publicURL = eng.MinDuration(), eng.PublicURL()
		var err error
		if settings, err = h.channelSettings(r.Context(), eng, h.visibleClusters(r, cluster), h.s.User(r).Super); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Items           []alertView      `json:"items"`
		Silences        []store.Silence  `json:"silences"`
		Channels        []string         `json:"channels"`
		MinDurationMs   int64            `json:"min_duration_ms"`
		ChannelSettings []channelSetting `json:"channel_settings"`
		PublicURL       string           `json:"public_url"`
	}{out, silences, channels, minDuration.Milliseconds(), settings, publicURL})
}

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
	// Expected names the operation declared on the cluster that expects this alert: nothing is sent for it, the page shows it (v31, F2).
	Expected *alerts.Expectation `json:"expected,omitempty"`
	Episode  *alertEpisodeOut    `json:"episode,omitempty"`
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
	if err := h.s.Store().DeleteSilence(r.Context(), id); err != nil {
		fail(err)
		return
	}
	// Under the cluster of the silence, as every entry that is about one is: the
	// journal keeps it from whoever has no role on that cluster.
	h.s.Audit(r, "alert.unsilence", cluster+"/"+strconv.FormatInt(id, 10), nil)
	w.WriteHeader(http.StatusNoContent)
}
