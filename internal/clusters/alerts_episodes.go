package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"koncierge/internal/alerts"
	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// historyItems is how many objects of each episode the history gives.
const historyItems = 10

// judgedLive is how old the date of judgment may be for what an episode going on holds to be said as of then.
const judgedLive = time.Minute

// maxHistory bounds the period that the history of the alerts reads: what the database keeps.
const maxHistory = 366 * 24 * time.Hour

// alertEpisodeOut is an episode as the page reads it.
type alertEpisodeOut struct {
	ID        int64    `json:"id"`
	Ref       string   `json:"ref"` // a-<id>, how the page names it
	Cluster   string   `json:"cluster"`
	Alert     string   `json:"alert"`
	Kind      string   `json:"kind"`
	Severity  string   `json:"severity"` // the worst it reached
	Subject   string   `json:"subject,omitempty"`
	Items     []string `json:"items,omitempty"`
	Total     int      `json:"total"`
	TotalPeak int      `json:"total_peak"`
	Opened    int64    `json:"opened"`
	Notified  int64    `json:"notified"` // 0: nothing was sent
	Closed    int64    `json:"closed"`   // 0: going on
	// ClosedBy is "rule_cut" when the rule was cut while the problem went on (nothing was sent then, not even
	// its end), "end_unknown" when it went away while Koncierge was stopped; absent otherwise.
	ClosedBy string `json:"closed_by,omitempty"`
	// Status is closed, taken, seen or not_seen, in that order of precedence.
	Status string `json:"status"`
	// ResolvedAlone says that it closed with nobody having taken it, because its problem went away: an episode closed
	// because its rule was cut (ClosedBy) was not resolved by itself.
	ResolvedAlone bool             `json:"resolved_alone"`
	Taken         *takenOut        `json:"taken,omitempty"`
	Seen          []store.Seen     `json:"seen"`
	Deliveries    []deliveryOut    `json:"deliveries"`
	Diagnosis     *store.Diagnosis `json:"diagnosis,omitempty"`
	Comment       *store.Comment   `json:"comment,omitempty"`
	// Root is the episode of the alert that this one was linked to (RootTouch of RootOf of its objects touching it); Linked, on a
	// root, the episodes linked to it (the detail of one episode only). Left out when there is no link.
	Root      int64              `json:"root,omitempty"`
	RootTouch int                `json:"root_touch,omitempty"`
	RootOf    int                `json:"root_of,omitempty"`
	Linked    []episodeLinkedOut `json:"linked,omitempty"`
	// Measures is the worst the episode measured; left out when nothing was.
	Measures json.RawMessage `json:"measures,omitempty"`
	// About says which of the objects asked for (on) the alert is about, judged on all those it names before any cut.
	About []string `json:"about,omitempty"`
	// AtWorst says that Severity, Total and Object.N are the worst of the whole episode, which went on after the
	// date it is judged at: they have no history. Its measures are left out.
	AtWorst bool `json:"at_worst,omitempty"`
	// Object, Follows and Silences are said by the history and with one episode only (describeEpisodes): an
	// alert of the list says its own beside its episode.
	Object   *alertObject        `json:"object,omitempty"`
	Follows  *followsOut         `json:"follows,omitempty"`
	Silences []episodeSilenceOut `json:"silences,omitempty"`
}

// episodeSilenceOut is a silence that covered an episode by itself while it lasted.
type episodeSilenceOut struct {
	From   int64  `json:"from"`
	Until  int64  `json:"until"`
	By     string `json:"by,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// episodeLinkedOut is an episode linked to a root, as the root says it.
type episodeLinkedOut struct {
	Episode int64  `json:"episode"`
	Alert   string `json:"alert"`
	Kind    string `json:"kind"`
	Subject string `json:"subject,omitempty"`
	Touch   int    `json:"touch"`
	Of      int    `json:"of"`
	Taken   bool   `json:"taken"`
	Closed  int64  `json:"closed"`
}

type takenOut struct {
	By   string `json:"by"`
	At   int64  `json:"at"`
	Note string `json:"note,omitempty"`
}

// deliveryOut is what a channel received of an episode. Error is the class of the last failure (never
// the text of the error, nor an address), NextTry the date of the next try and Tries how many were made.
type deliveryOut struct {
	Channel    string `json:"channel"`
	First      int64  `json:"first"`
	Last       int64  `json:"last"`
	Sent       int    `json:"sent"`
	Reminders  int    `json:"reminders"`
	Error      string `json:"error,omitempty"`
	ErrorSince int64  `json:"error_since,omitempty"`
	NextTry    int64  `json:"next_try,omitempty"`
	Tries      int    `json:"tries,omitempty"`
	// NextReminder is when the channel next repeats the alert, while nobody has taken it and the channel has
	// an interval; absent otherwise.
	NextReminder int64 `json:"next_reminder,omitempty"`
}

// visibleClusters lists the clusters an answer is about: the one named, or those that the caller has a role
// on. Never empty: the store reads all of them for an empty list.
func (h *handlers) visibleClusters(r *http.Request, cluster string) []string {
	if cluster != "" {
		return []string{cluster}
	}
	me := h.s.User(r)
	out := []string{}
	for _, c := range h.reg.List() {
		if me.RoleOn(c.Cfg.ID) != auth.RoleNone {
			out = append(out, c.Cfg.ID)
		}
	}
	if len(out) == 0 {
		return []string{"\x00"} // no cluster: nothing is read
	}
	return out
}

// alertObject is what an alert is about. Name is left out when there are several objects, N of them (1 at least).
type alertObject struct {
	Kind string `json:"kind"` // topic, group, broker, connector, machine, rack or cluster
	Name string `json:"name,omitempty"`
	N    int    `json:"n"`
}

// objectOf says what the alert of e is about, on the cluster c.
func objectOf(c *Cluster, e store.Episode) alertObject {
	o := episodeObjectOf(c, e)
	out := alertObject{Kind: o.Kind, Name: o.Name, N: max(e.Total, 1)}
	switch {
	case e.Kind == diag.KindRackLost: // the chronicle has no rack nor machine: the subject is the one object
		out.Kind, out.Name = "rack", e.Subject
	case e.Kind == diag.KindMachineLost:
		out.Kind, out.Name = "machine", e.Subject
	case e.Total > 1 && o.Name != e.Subject:
		out.Name = ""
	}
	return out
}

// episodeViews gives the episodes as the page reads them, with who saw them and what the channels received.
// With detail, the objects, the diagnosis and the comment come too.
func (h *handlers) episodeViews(ctx context.Context, eps []store.Episode, detail bool) ([]alertEpisodeOut, error) {
	st := h.s.Store()
	ids := make([]int64, len(eps))
	for i, e := range eps {
		ids[i] = e.ID
	}
	seen, err := st.SeenBy(ctx, ids)
	if err != nil {
		return nil, err
	}
	delivered, err := st.Deliveries(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]alertEpisodeOut, len(eps))
	for i, e := range eps {
		v := alertEpisodeOut{ID: e.ID, Ref: fmt.Sprintf("a-%d", e.ID), Cluster: e.Cluster, Alert: e.Alert, Kind: e.Kind, Severity: e.Severity,
			Subject: e.Subject, Total: e.Total, TotalPeak: e.TotalPeak, Opened: e.Opened, Notified: e.Notified, Closed: e.Closed, ClosedBy: e.ClosedBy,
			Root: e.Root, RootTouch: e.RootTouch, RootOf: e.RootOf, Measures: e.Measures, Seen: seen[e.ID], Deliveries: []deliveryOut{}}
		if v.Seen == nil {
			v.Seen = []store.Seen{}
		}
		if e.TakenBy != "" {
			v.Taken = &takenOut{By: e.TakenBy, At: e.Taken, Note: e.TakenNote}
		}
		switch {
		case e.Closed != 0:
			v.Status, v.ResolvedAlone = "closed", e.TakenBy == "" && e.ClosedBy != store.ClosedByRuleCut
		case e.TakenBy != "":
			v.Status = "taken"
		case len(v.Seen) > 0:
			v.Status = "seen"
		default:
			v.Status = "not_seen"
		}
		var tries map[string]store.Try
		for _, d := range delivered[e.ID] {
			o := deliveryOut{Channel: d.Channel, First: d.First, Last: d.Last, Sent: d.Sent, Reminders: d.Reminders, Error: d.ErrorClass, ErrorSince: d.ErrorSince}
			if d.ErrorClass != "" && e.Closed == 0 {
				if tries == nil {
					if tries, err = st.PendingTries(ctx, e.Cluster, e.Alert); err != nil {
						return nil, err
					}
				}
				o.NextTry, o.Tries = tries[d.Channel].NextAt, tries[d.Channel].Tries
			}
			if h.reg.alerts != nil && e.Closed == 0 && e.TakenBy == "" {
				o.NextReminder = h.reg.alerts.NextReminder(d)
			}
			v.Deliveries = append(v.Deliveries, o)
		}
		if detail {
			v.Items, v.Diagnosis, v.Comment = e.Items, e.Diagnosis, e.Comment
		}
		out[i] = v
	}
	return out, nil
}

// judgeAt gives an episode, read at now, as it was at to (ms): what happened later is not said.
func (v *alertEpisodeOut) judgeAt(to, now int64) {
	if v.Closed > to || v.Closed == 0 && to < now-judgedLive.Milliseconds() {
		v.AtWorst, v.Measures, v.Total = true, nil, max(v.Total, v.TotalPeak)
		if o := v.Object; o != nil {
			o.N = max(v.Total, 1)
			if o.N > 1 && o.Name != v.Subject {
				o.Name = ""
			}
		}
	}
	if v.Closed > to {
		v.Closed, v.ClosedBy = 0, ""
	}
	if v.Taken != nil && v.Taken.At > to {
		v.Taken = nil
	}
	v.Seen = slices.DeleteFunc(v.Seen, func(x store.Seen) bool { return x.At > to })
	closed := v.Closed != 0
	v.ResolvedAlone = v.ResolvedAlone && closed
	switch {
	case closed:
		v.Status = "closed"
	case v.Taken != nil:
		v.Status = "taken"
	case len(v.Seen) > 0:
		v.Status = "seen"
	default:
		v.Status = "not_seen"
	}
}

// describeEpisodes adds to views, those of eps, what each is about, the root it follows and the silences that
// covered it alone (of the cluster, its kind or its subject), those lifted since included.
func (h *handlers) describeEpisodes(ctx context.Context, clusters []string, eps []store.Episode, views []alertEpisodeOut) error {
	if len(eps) == 0 {
		return nil
	}
	follows, err := h.follows(ctx, clusters, eps)
	if err != nil {
		return err
	}
	now := h.reg.clk.Now().UnixMilli() + 1
	oldest := now
	for _, e := range eps {
		oldest = min(oldest, e.Opened)
	}
	silences, err := h.s.Store().SilencesBetween(ctx, clusters, oldest, now)
	if err != nil {
		return err
	}
	for i, e := range eps {
		c, ok := h.reg.Get(e.Cluster)
		if !ok {
			c = &Cluster{}
		}
		object := objectOf(c, e)
		views[i].Object, views[i].Follows = &object, follows[e.ID]
		end := e.Closed
		if end == 0 {
			end = now
		}
		for _, v := range silences {
			if v.Cluster != e.Cluster || v.Until <= e.Opened || v.Created >= end {
				continue
			}
			if _, covers := alerts.CoveredBy([]store.Silence{v}, e.Kind, e.Subject, e.Items, e.Total); covers {
				views[i].Silences = append(views[i].Silences, episodeSilenceOut{From: v.Created, Until: v.Until, By: v.Author, Reason: v.Reason})
			}
		}
	}
	return nil
}

// askedOn reads the objects whose alerts are asked for (on), none when the request names none.
func askedOn(r *http.Request) ([]alerts.On, error) {
	v := r.URL.Query().Get("on")
	if v == "" {
		return nil, nil
	}
	on, err := alerts.ParseOn(v)
	if err != nil {
		return nil, api.BadRequest("on " + err.Error())
	}
	return on, nil
}

// aboutWhich gives the objects of on that an alert of the cluster is about: listed are those its record keeps and, while
// it goes on, the last pass of the alerts may name more (Issue.Objects), for the kinds that keep them. also is that of
// alerts.AboutWhich for this cluster (ofTheirPlaces).
func (h *handlers) aboutWhich(cluster, alert, kind, subject string, object *alertObject, listed []string, going bool, on []alerts.On, also map[alerts.On][]alerts.On) []string {
	if len(on) == 0 {
		return nil
	}
	a := alerts.Alerted{Kind: kind, Subject: subject, Items: listed}
	if object != nil {
		a.ObjectKind, a.ObjectName = object.Kind, object.Name
	}
	if c, ok := h.reg.Get(cluster); ok && going {
		if m := c.fleetNow(); m != nil {
			for _, is := range m.Issues {
				if is.ID == alert {
					a.Items = slices.Concat(a.Items, is.Objects)
				}
			}
		}
	}
	return alerts.AboutWhich(a, on, also)
}

// ofTheirPlaces gives, for a cluster, the objects whose alerts are also those of a broker of on: its machine and its rack
// (a loss of either is named by them alone). They are those of the latest capture and of the brokers ever seen, without
// a call to the cluster, read once for all the alerts of a request.
func (h *handlers) ofTheirPlaces(ctx context.Context, on []alerts.On) func(cluster string) map[alerts.On][]alerts.On {
	read := map[string]map[alerts.On][]alerts.On{}
	return func(cluster string) map[alerts.On][]alerts.On {
		if also, ok := read[cluster]; ok || !slices.ContainsFunc(on, func(o alerts.On) bool { return o.Kind == "broker" }) {
			return also
		}
		also := map[alerts.On][]alerts.On{}
		read[cluster] = also
		c, ok := h.reg.Get(cluster)
		if !ok || c.coll == nil {
			return also
		}
		in, ok := c.operationInput(ctx)
		if !ok {
			return also
		}
		domains := diag.BrokerDomains(in)
		for _, o := range on {
			id, err := strconv.ParseInt(o.Name, 10, 32)
			if o.Kind != "broker" || err != nil {
				continue
			}
			if d, known := domains[int32(id)]; known {
				also[o] = []alerts.On{{Kind: "host", Name: d.Machine}}
				if d.Rack != "" {
					also[o] = append(also[o], alerts.On{Kind: "rack", Name: d.Rack})
				}
			}
		}
		return also
	}
}

// alertHistory lists the episodes that cover some of a period, going on or closed, the latest to open first:
// of one cluster, or of those the caller has a role on.
func (h *handlers) alertHistory(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	cluster := q.Get("cluster")
	if cluster != "" && !h.visible(r, cluster) {
		h.s.Fail(w, r, api.NotFound("unknown cluster"))
		return
	}
	now := h.reg.clk.Now().UnixMilli()
	to, from := now, now-24*time.Hour.Milliseconds()
	judged := int64(0) // where the episodes are judged, apart from where they are read: the rest of a cut page stops earlier
	for name, dst := range map[string]*int64{"from": &from, "to": &to, "judged_at": &judged} {
		if v := q.Get(name); v != "" {
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || n < 0 {
				h.s.Fail(w, r, api.BadRequest(name+" is a date in milliseconds"))
				return
			}
			*dst = n
		}
	}
	if from >= to || time.Duration(to-from)*time.Millisecond > maxHistory {
		h.s.Fail(w, r, api.BadRequest("the period starts before it ends and holds a year at most"))
		return
	}
	if judged == 0 {
		judged = to
	}
	if judged < to {
		h.s.Fail(w, r, api.BadRequest("judged_at is not before to"))
		return
	}
	on, err := askedOn(r)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	eps, err := h.s.Store().EpisodesBetween(r.Context(), h.visibleClusters(r, cluster), from, to)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// The cut drops the oldest openings first: those still going on at the end of the period are read apart.
	truncated, next := len(eps) >= store.EpisodeLimit, int64(0)
	if truncated {
		next = eps[len(eps)-1].Opened + 1
		open, err := h.s.Store().EpisodesOpenAt(r.Context(), h.visibleClusters(r, cluster), to)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		had := make(map[int64]bool, len(eps))
		for _, e := range eps {
			had[e.ID] = true
		}
		// All of them opened no later than the oldest of the cut, so the order holds.
		eps = append(eps, slices.DeleteFunc(open, func(e store.Episode) bool { return had[e.ID] })...)
	}
	views, err := h.episodeViews(r.Context(), eps, false)
	if err == nil {
		err = h.describeEpisodes(r.Context(), h.visibleClusters(r, cluster), eps, views)
	}
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	places := h.ofTheirPlaces(r.Context(), on)
	for i := range views {
		views[i].judgeAt(judged, now)
		e := eps[i]
		views[i].About = h.aboutWhich(e.Cluster, e.Alert, e.Kind, e.Subject, views[i].Object, e.Items, e.Closed == 0, on, places(e.Cluster))
	}
	var summary *alertsPast
	if cluster != "" {
		asked := views // with objects asked for, the summary is that of the episodes about them
		if len(on) > 0 {
			asked = slices.DeleteFunc(slices.Clone(views), func(v alertEpisodeOut) bool { return len(v.About) == 0 })
		}
		follows := make([]*followsOut, len(asked))
		for i := range asked {
			follows[i] = asked[i].Follows
		}
		c, roots, err := h.followed(r.Context(), cluster, follows)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		summary = summarizePast(c, asked, roots, judged)
	}
	// The first objects of each, for the table and its export; all of them come with one episode.
	for i := range views {
		views[i].Items = eps[i].Items[:min(len(eps[i].Items), historyItems)]
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Summary   *alertsPast       `json:"summary,omitempty"`
		Episodes  []alertEpisodeOut `json:"episodes"`
		From      int64             `json:"from"`
		To        int64             `json:"to"`
		JudgedAt  int64             `json:"judged_at"`
		Truncated bool              `json:"truncated"`
		Next      int64             `json:"next,omitempty"`
	}{summary, views, from, to, judged, truncated, next})
}

// alertEpisode gives one episode, closed ones included, with its diagnosis and its comment. The cluster is
// asked for and checked: an episode of another cluster is not found.
func (h *handlers) alertEpisode(w http.ResponseWriter, r *http.Request) {
	cluster := r.URL.Query().Get("cluster")
	if cluster == "" {
		h.s.Fail(w, r, api.BadRequest("the cluster is required"))
		return
	}
	if !h.visible(r, cluster) {
		h.s.Fail(w, r, api.NotFound("unknown cluster"))
		return
	}
	id, err := strconv.ParseInt(r.PathValue("episode"), 10, 64)
	if err != nil {
		h.s.Fail(w, r, api.NotFound("unknown alert"))
		return
	}
	e, err := h.s.Store().EpisodeByID(r.Context(), id)
	if err == store.ErrNotFound || (err == nil && e.Cluster != cluster) {
		h.s.Fail(w, r, api.NotFound("unknown alert"))
		return
	}
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	views, err := h.episodeViews(r.Context(), []store.Episode{e}, true)
	if err == nil {
		err = h.describeEpisodes(r.Context(), []string{cluster}, []store.Episode{e}, views)
	}
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	linked, err := h.s.Store().EpisodesLinkedTo(r.Context(), []int64{id})
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	for _, l := range linked {
		views[0].Linked = append(views[0].Linked, episodeLinkedOut{Episode: l.ID, Alert: l.Alert, Kind: l.Kind, Subject: l.Subject,
			Touch: l.RootTouch, Of: l.RootOf, Taken: l.TakenBy != "", Closed: l.Closed})
	}
	api.WriteJSON(w, http.StatusOK, views[0])
}

// alertsSeen notes that the caller opened every alert going on of a cluster ("Tout marquer comme vu"): the same
// right as for one (any role on the cluster), the first time of each alert is kept. It says how many were newly seen.
func (h *handlers) alertsSeen(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Cluster string `json:"cluster"`
	}
	if err := api.DecodeJSON(r, &body); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if !h.visible(r, body.Cluster) {
		h.s.Fail(w, r, api.NotFound("unknown cluster"))
		return
	}
	n, err := h.s.Store().MarkAllSeen(r.Context(), body.Cluster, h.s.User(r).Name, h.reg.clk.Now().UnixMilli())
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Marked int `json:"marked"`
	}{n})
}

// maxTakeNote bounds the word that goes with taking an alert, in characters.
const maxTakeNote = 200

// alertSeen notes that the caller opened the detail of an episode: the first time counts. Anyone with a
// role on its cluster may; for a cluster without one the episode is not found.
func (h *handlers) alertSeen(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("episode"), 10, 64)
	if err != nil {
		h.s.Fail(w, r, api.NotFound("unknown alert"))
		return
	}
	cluster, err := h.s.Store().EpisodeCluster(r.Context(), id)
	if err == nil && !h.visible(r, cluster) {
		err = store.ErrNotFound
	}
	if err == store.ErrNotFound {
		h.s.Fail(w, r, api.NotFound("unknown alert"))
		return
	}
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	first, err := h.s.Store().MarkSeen(r.Context(), id, h.s.User(r).Name, h.reg.clk.Now().UnixMilli())
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, struct {
		First bool `json:"first"`
	}{first})
}

// alertTake marks alerts as taken by the caller, with a word: an operator of the cluster, which the ids are
// bound to. An id that is not an open alert of that cluster refuses all. Nothing is written to Kafka.
func (h *handlers) alertTake(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Cluster string  `json:"cluster"`
		IDs     []int64 `json:"ids"`
		Note    string  `json:"note"`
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
	note := strings.TrimSpace(body.Note)
	if note == "" || utf8.RuneCountInString(note) > maxTakeNote {
		h.s.Fail(w, r, api.BadRequest("a word is asked for, "+strconv.Itoa(maxTakeNote)+" characters at most"))
		return
	}
	if len(body.IDs) == 0 || len(body.IDs) > store.EpisodeLimit {
		h.s.Fail(w, r, api.BadRequest("one to "+strconv.Itoa(store.EpisodeLimit)+" alerts"))
		return
	}
	n, err := h.s.Store().TakeEpisodes(r.Context(), body.Cluster, body.IDs, h.s.User(r).Name, note, h.reg.clk.Now().UnixMilli())
	if errors.Is(err, store.ErrNotTakeable) {
		h.s.Fail(w, r, api.Error(http.StatusConflict, "conflict", "an alert asked for is not open on this cluster: nothing was taken"))
		return
	}
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	refs := make([]string, len(body.IDs))
	for i, id := range body.IDs {
		refs[i] = "a-" + strconv.FormatInt(id, 10)
	}
	h.s.Audit(r, "alert.take", body.Cluster+"/"+strings.Join(refs, ","), map[string]any{"ids": body.IDs, "note": note})
	api.WriteJSON(w, http.StatusOK, struct {
		Taken int `json:"taken"`
	}{n})
}
