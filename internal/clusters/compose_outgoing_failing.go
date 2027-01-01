package clusters

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"koncierge/internal/alerts"
	"koncierge/internal/store"
)

// What did not arrive: the queue says what waits for a new try, the deliveries what failed for good. Neither holds the
// text of an error, only its class.

const (
	stateFailing    = "failing"
	stateGivenUp    = "given_up"
	stateMailFailed = "mail_failed"
	stateUnsure     = "unsure"
	stateSending    = "sending"
	stateOK         = "ok"

	outgoingAlertsMax = 200
	outgoingTextMax   = 2000 // characters of the text that waits: a digest can be long
	outgoingRelayMin  = 2    // mail channels failing alike before the relay is named
)

// outgoingStates are the states of a channel, the worst first: a channel has the first that is true of it.
var outgoingStates = []string{stateFailing, stateGivenUp, stateMailFailed, stateUnsure, stateSending, stateOK}

// outgoingFailing is why a channel does not take the alerts. Given up, no try is planned: Tries and Next are absent.
type outgoingFailing struct {
	Since  int64  `json:"since"`
	Reason string `json:"reason"`
	Tries  int    `json:"tries,omitempty"`
	Max    int    `json:"max"`
	Next   int64  `json:"next,omitempty"`
	// Text is what waits to leave, without its link.
	Text  string            `json:"text,omitempty"`
	Alert *outgoingAlertRef `json:"alert,omitempty"`
	// Message is what was lost when no alert says it: a message given up (an approval, an event).
	Message *outgoingMessageRef `json:"message,omitempty"`
}

// outgoingMessageRef names a message that is no alert: its kind is approval or event.
type outgoingMessageRef struct {
	Cluster string `json:"cluster"`
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	// Approval names the request of an approval message; absent for an event and for the abandons written before it was kept.
	Approval *outgoingApproval `json:"approval,omitempty"`
}

type outgoingApproval struct {
	ID     int64  `json:"id"`
	State  string `json:"state"`
	Kind   string `json:"kind"`
	Target string `json:"target"`
	// Unknown: the request ran and Kafka did not answer; absent when false.
	Unknown bool `json:"unknown,omitempty"`
}

func approvalRef(a *store.LostApproval) *outgoingApproval {
	if a == nil {
		return nil
	}
	return &outgoingApproval{a.ID, a.State, a.Kind, a.Target, a.Unknown}
}

// outgoingMessage is a message given up in the period: the alerts keep their failure, an approval and an event do not.
type outgoingMessage struct {
	outgoingMessageRef
	Channel string `json:"channel"`
	At      int64  `json:"at"`
	// Error is the class of the failure.
	Error string `json:"error"`
	Tries int    `json:"tries"`
}

type outgoingSeverities struct {
	Severe int `json:"severe"`
	Warn   int `json:"warn"`
	Info   int `json:"info"`
}

func (s *outgoingSeverities) add(severity string) {
	switch severity {
	case "severe":
		s.Severe++
	case "warn":
		s.Warn++
	case "info":
		s.Info++
	}
}

// outgoingRungs counts the alerts of the period once each, whatever the number of channels they went to.
type outgoingRungs struct {
	Severe outgoingRung `json:"severe"`
	Warn   outgoingRung `json:"warn"`
	Info   outgoingRung `json:"info"`
}

type outgoingRung struct {
	N int `json:"n"`
	// Here counts those of the cluster asked for; absent when none is.
	Here *int `json:"here,omitempty"`
}

func (r *outgoingRungs) count(episodes map[int64]store.Episode, here string) {
	var n, mine outgoingSeverities
	for _, e := range episodes {
		n.add(e.Severity)
		if e.Cluster == here {
			mine.add(e.Severity)
		}
	}
	r.Severe, r.Warn, r.Info = outgoingRung{N: n.Severe}, outgoingRung{N: n.Warn}, outgoingRung{N: n.Info}
	if here != "" {
		r.Severe.Here, r.Warn.Here, r.Info.Here = &mine.Severe, &mine.Warn, &mine.Info
	}
}

// outgoingUndelivered keeps apart what may still leave and what never will: the two are never added.
type outgoingUndelivered struct {
	Waiting int `json:"waiting"`
	GivenUp int `json:"given_up"`
}

type outgoingAlertRef struct {
	Cluster string `json:"cluster"`
	// ID is the number of the opening of the alert.
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

type outgoingAlert struct {
	outgoingAlertRef
	Severity string `json:"severity"`
	Channel  string `json:"channel"`
	First    int64  `json:"first"`
	Last     int64  `json:"last"`
	Sent     int    `json:"sent"`
	// Error is the class of the failure of what has not arrived, absent otherwise.
	Error string `json:"error,omitempty"`
	// GivenUp: no new try is planned for it on this channel (it is counted in `undelivered.given_up`); absent when false.
	GivenUp bool `json:"given_up,omitempty"`
}

func (c *outgoingChannel) state() string {
	switch {
	case c.Failing != nil && c.Failing.Tries > 0:
		return stateFailing
	case c.Failing != nil:
		return stateGivenUp
	case c.Refused > 0:
		return stateMailFailed
	case c.Unsure > 0:
		return stateUnsure
	case c.sending:
		return stateSending
	}
	return stateOK
}

// outgoingRelay is a failure that the mail channels share: the relay rather than a recipient.
type outgoingRelay struct {
	Reason   string   `json:"reason"`
	Since    int64    `json:"since"`
	Channels []string `json:"channels"`
}

type outgoingTotal struct {
	Sent    int `json:"sent"`
	Waiting int `json:"waiting"`
	// Failed counts the alerts given up, one per channel, the messages given up that are no alert, and the messages refused.
	Failed int `json:"failed"`
	Unsure int `json:"unsure"`
	// AlertsWaiting counts the alerts that wait for a new try, each once: Waiting counts lines, one per channel.
	AlertsWaiting int `json:"alerts_waiting"`
}

// waitingText is the text of a line of the queue as it will leave, without its link.
// The mail, Teams and Mattermost lines say the clear text, the others the codes they will send.
func waitingText(e *alerts.Engine, channel string, n alerts.Notification) string {
	n.Link = ""
	text := []rune(n.Text())
	if e != nil {
		text = []rune(e.TextFor(channel, n))
	}
	if len(text) > outgoingTextMax {
		return string(text[:outgoingTextMax]) + "…"
	}
	return string(text)
}

// relayOf names the reason that most mail channels fail for, when two at least do.
func relayOf(channels []*outgoingChannel) *outgoingRelay {
	// A mail that left since a failure says that the relay answers.
	var left int64
	for _, c := range channels {
		if c.Kind == alerts.ChannelMail {
			left = max(left, c.Last)
		}
	}
	by := map[string]*outgoingRelay{}
	for _, c := range channels {
		if c.Kind != alerts.ChannelMail {
			continue
		}
		var reason string
		var since int64
		if c.Failing != nil {
			if c.Failing.Since > left {
				reason, since = c.Failing.Reason, c.Failing.Since
			}
		} else {
			for _, r := range c.refusals {
				if r.at > left { // the oldest of those is kept
					reason, since = r.reason, r.at
				}
			}
		}
		if reason == "" {
			continue
		}
		g := by[reason]
		if g == nil {
			g = &outgoingRelay{Reason: reason, Since: since}
			by[reason] = g
		}
		g.Since = min(g.Since, since)
		g.Channels = append(g.Channels, c.ID)
	}
	var out *outgoingRelay
	for _, reason := range slices.Sorted(maps.Keys(by)) {
		if g := by[reason]; len(g.Channels) >= outgoingRelayMin && (out == nil || len(g.Channels) > len(out.Channels)) {
			out = g
		}
	}
	if out != nil {
		slices.Sort(out.Channels)
	}
	return out
}

// alertTitle is the line of an alert without its severity and its cluster, which have their own fields.
func alertTitle(n alerts.Notification) string {
	n.Phase, n.Link = "", ""
	_, title, _ := strings.Cut(n.Headline(), ": ")
	return title
}

type alertLine struct {
	episode int64
	channel string
}

// outgoingAlerts fills the alerts of the answer and what each channel waits for.
func (h *handlers) outgoingAlerts(ctx context.Context, out *outgoingAnswer, clusters []string, here string, from, to int64, channel func(string) *outgoingChannel) error {
	st := h.s.Store()
	queued, err := st.QueuedLines(ctx, clusters)
	if err != nil {
		return err
	}
	delivered, err := st.PeriodDeliveries(ctx, clusters, from, to)
	if err != nil {
		return err
	}
	rows := map[alertLine]*store.Delivery{}
	for i, d := range delivered {
		rows[alertLine{d.Episode, d.Channel}] = &delivered[i]
	}

	// A line that was tried fails; the one tried the most speaks for the channel.
	type failure struct {
		line  store.QueuedLine
		note  alerts.Notification
		since int64
	}
	failures := map[string]*failure{}
	pending, held := map[alertLine]string{}, map[alertLine]bool{}
	for _, l := range queued {
		var n alerts.Notification
		if json.Unmarshal(l.Payload, &n) != nil {
			continue // the engine drops it
		}
		if l.Held {
			for _, ep := range n.Episodes() {
				held[alertLine{ep, l.Channel}] = true
			}
		}
		if l.Tries == 0 {
			continue
		}
		reason, since := cmp.Or(l.FailClass, alerts.ReasonOther), l.FailMs
		for _, ep := range n.Episodes() {
			k := alertLine{ep, l.Channel}
			pending[k] = reason
			if d := rows[k]; since == 0 && d != nil { // a line that failed before its date was kept
				since = d.ErrorSince
			}
		}
		f := failures[l.Channel]
		if f == nil {
			f = &failure{line: l, note: n, since: since}
			failures[l.Channel] = f
		} else if l.Tries > f.line.Tries {
			f.line, f.note = l, n
		}
		if since > 0 && (f.since == 0 || since < f.since) {
			f.since = since
		}
	}
	for _, l := range queued {
		if failures[l.Channel] != nil && !l.Held {
			channel(l.Channel).Waiting++
		}
	}

	// The alerts that the queue names and no delivery does: a digest that waits, what the cap keeps.
	var ids []int64
	for _, d := range delivered {
		ids = append(ids, d.Episode)
	}
	for _, m := range []map[alertLine]bool{held, keys(pending)} {
		for k := range m {
			ids = append(ids, k.episode)
			if rows[k] == nil {
				rows[k] = &store.Delivery{Episode: k.episode, Channel: k.channel}
			}
		}
	}
	slices.Sort(ids)
	episodes, err := st.EpisodesByID(ctx, clusters, slices.Compact(ids))
	if err != nil {
		return err
	}
	byID := make(map[int64]store.Episode, len(episodes))
	for _, e := range episodes {
		byID[e.ID] = e
	}
	ref := func(e store.Episode) outgoingAlertRef {
		return outgoingAlertRef{Cluster: e.Cluster, ID: e.ID, Title: alertTitle(alerts.Notification{Severity: e.Severity, Cluster: e.Cluster,
			Kind: e.Kind, Subject: e.Subject, Items: e.Items, Total: e.Total})}
	}

	type row struct {
		outgoingAlert
		at int64 // the last thing that happened
	}
	var list []row
	abandoned := map[string]*store.Delivery{}
	rung := map[int64]store.Episode{}
	waiting, last := map[int64]bool{}, map[string]*store.Delivery{}
	for k, d := range rows {
		e, ok := byID[k.episode]
		if !ok {
			continue
		}
		rung[e.ID] = e
		c := channel(k.channel)
		c.Alerts.add(e.Severity)
		a := outgoingAlert{Severity: e.Severity, Channel: k.channel, First: d.First, Last: d.Last, Sent: d.Sent, Error: d.ErrorClass}
		a.Cluster, a.ID = e.Cluster, e.ID
		if reason, ok := pending[k]; ok {
			c.Undelivered.Waiting++
			waiting[e.ID] = true
			if a.Error == "" && d.First == 0 {
				a.Error = reason
			}
		} else if d.ErrorClass != "" {
			c.Undelivered.GivenUp++
			a.GivenUp = true
			out.Total.Failed++
			if last := abandoned[k.channel]; last == nil || d.ErrorSince > last.ErrorSince {
				abandoned[k.channel] = d
			}
		}
		if l := last[k.channel]; d.Last > 0 && (l == nil || d.Last > l.Last || d.Last == l.Last && d.Episode > l.Episode) {
			last[k.channel] = d
		}
		list = append(list, row{a, max(d.Last, d.ErrorSince)})
	}
	out.Total.AlertsWaiting = len(waiting)
	for ch, d := range last {
		channel(ch).LastTitle = ref(byID[d.Episode]).Title
	}
	out.Rung.count(rung, here)
	slices.SortFunc(list, func(a, b row) int {
		return cmp.Or(cmp.Compare(min(len(b.Error), 1), min(len(a.Error), 1)), cmp.Compare(b.at, a.at),
			cmp.Compare(b.ID, a.ID), cmp.Compare(a.Channel, b.Channel))
	})
	if len(list) > outgoingAlertsMax {
		list, out.Partial = list[:outgoingAlertsMax], true
	}
	for _, a := range list {
		a.Title = ref(byID[a.ID]).Title
		out.Alerts = append(out.Alerts, a.outgoingAlert)
	}

	for ch, d := range abandoned {
		a := ref(byID[d.Episode])
		channel(ch).Failing = &outgoingFailing{Since: d.ErrorSince, Reason: d.ErrorClass, Max: alerts.MaxTries, Alert: &a}
	}
	for ch, f := range failures { // a line still tried outweighs what was given up
		n := f.note
		fail := &outgoingFailing{Since: f.since, Reason: cmp.Or(f.line.FailClass, alerts.ReasonOther), Tries: f.line.Tries, Max: alerts.MaxTries, Next: f.line.Next, Text: waitingText(h.reg.alerts, ch, n)}
		if eps := n.Episodes(); len(eps) == 1 {
			if e, ok := byID[eps[0]]; ok {
				a := ref(e)
				fail.Alert = &a
			}
		}
		channel(ch).Failing = fail
	}
	return nil
}

// outgoingLost fills the messages given up, which the audit trail keeps: the list (outgoingAlertsMax at most), what each
// channel counts, and the failure of a channel that fails for nothing else.
func (h *handlers) outgoingLost(ctx context.Context, out *outgoingAnswer, clusters []string, from, to int64, channel func(string) *outgoingChannel) error {
	st := h.s.Store()
	by, err := st.LostByChannel(ctx, clusters, from, to)
	if err != nil {
		return err
	}
	if len(by) == 0 {
		return nil
	}
	list, err := st.LostMessages(ctx, clusters, from, to, outgoingAlertsMax+1)
	if err != nil {
		return err
	}
	if len(list) > outgoingAlertsMax {
		list, out.MessagesPartial = list[:outgoingAlertsMax], true
	}
	for _, m := range list {
		out.Messages = append(out.Messages, outgoingMessage{outgoingMessageRef{m.Cluster, m.Kind, m.Title, approvalRef(m.Approval)}, m.Channel, m.At, cmp.Or(m.Reason, alerts.ReasonOther), m.Tries})
	}
	for ch, l := range by {
		c := channel(ch)
		c.Lost = l.N
		out.Total.Failed += l.N
		// The latest given-up message speaks for the channel; a line still tried outweighs it.
		if c.Failing == nil || (c.Failing.Tries == 0 && c.Failing.Since < l.At) {
			c.Failing = &outgoingFailing{Since: l.At, Reason: cmp.Or(l.Reason, alerts.ReasonOther), Max: alerts.MaxTries, Message: &outgoingMessageRef{l.Cluster, l.Kind, l.Title, approvalRef(l.Approval)}}
		}
	}
	return nil
}

func keys(m map[alertLine]string) map[alertLine]bool {
	out := make(map[alertLine]bool, len(m))
	for k := range m {
		out[k] = true
	}
	return out
}
