package alerts

import (
	"cmp"
	"net/url"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// notifySet is alerts.notify as the engine holds it: replaced whole by SetNotify, never changed once
// published, so that a delivery that is under way reads one set or the other.
type notifySet struct {
	publicURL string
	rules     map[string]channelRule
}

// channelRule is what a channel is set to: the least severity it hears and the interval of its reminders.
type channelRule struct {
	minSeverity string
	reminder    time.Duration
	kind        string // generic, teams, mattermost or template
	template    string
	maxPerHour  int // 0: no cap
}

// SetNotify puts alerts.notify in force (the base of the links, the least severity and the reminders of the
// channels), while the engine runs. An entry for a channel that is not configured is kept and does nothing.
func (e *Engine) SetNotify(n config.AlertNotify) {
	ns := &notifySet{publicURL: strings.TrimRight(n.PublicURL, "/"), rules: make(map[string]channelRule, len(n.Channels))}
	for _, c := range n.Channels {
		min := c.MinSeverity
		if min == "" {
			min = diag.Info
		}
		kind := c.Type
		if kind == "" {
			kind = "generic"
		}
		ns.rules[c.Channel] = channelRule{minSeverity: min, reminder: time.Duration(c.Reminder), kind: kind, template: c.Template, maxPerHour: c.MaxPerHour}
	}
	e.notify.Store(ns)
}

func (e *Engine) notifyNow() *notifySet {
	if ns := e.notify.Load(); ns != nil {
		return ns
	}
	return &notifySet{}
}

// ChannelSetting gives the least severity a channel hears (info, all, when it has no setting) and the
// interval of its reminders (0: none).
func (e *Engine) ChannelSetting(channel string) (minSeverity string, reminder time.Duration) {
	if r, ok := e.notifyNow().rules[channel]; ok {
		return r.minSeverity, r.reminder
	}
	return diag.Info, 0
}

// ChannelKind gives the form of the messages of a channel (generic when it has no setting), the body of its
// template (kind template only) and its cap by hour (0: none).
func (e *Engine) ChannelKind(channel string) (kind, template string, maxPerHour int) {
	if r, ok := e.notifyNow().rules[channel]; ok {
		return r.kind, r.template, r.maxPerHour
	}
	return "generic", "", 0
}

// ChannelType gives the type that alerts.notify sets for a channel, false when the organization sets none for it.
func (e *Engine) ChannelType(channel string) (string, bool) {
	r, ok := e.notifyNow().rules[channel]
	return r.kind, ok
}

// PublicURL is the base of the links of the messages, with no trailing slash; empty: no link.
func (e *Engine) PublicURL() string { return e.notifyNow().publicURL }

// hears says whether a channel hears a severity: one under its least severity does not.
func (e *Engine) hears(channel, severity string) bool {
	min, _ := e.ChannelSetting(channel)
	return !diag.Worse(min, severity)
}

// Tells gives the channels that the start of an alert of this kind about these objects would reach, teams being
// those that the diagnosis found among them. With no severity, that of a problem not found yet, the channels that
// hear a warning. It reads the settings in force, never the cluster.
func (e *Engine) Tells(kind, severity string, objects, teams []string) []string {
	if e.Excluded(kind) {
		return []string{}
	}
	return e.channelsFor(Notification{Kind: kind, Severity: cmp.Or(severity, diag.Warn), Items: objects}, teams)
}

// Held says whether a silence or a declared operation holds back the start of an alert: what an operation expects
// is what the last pass of the alerts was told, the operation is not asked again.
func (e *Engine) Held(a store.Alert, silences []store.Silence) bool {
	_, expected := e.ExpectedBy(a.Cluster, a.ID)
	return expected || silenced(silences, a.Kind, a.Subject, a.Items, a.Total)
}

// linkOf gives the address of the page a notification is about, or "" when no public address is set:
// an alert (and its reminders) is its page, on its episode when it has one; the rule of an event is the
// events page of its cluster. The address is never deduced from a request.
func (e *Engine) linkOf(n Notification) string {
	base := e.PublicURL()
	if base == "" || n.Cluster == "" {
		return ""
	}
	cluster := base + "/c/" + url.PathEscape(n.Cluster)
	switch {
	case n.Phase == PhaseEvent:
		return cluster + "/events"
	case n.Phase == PhaseApproval:
		return approvalLink(base, n.Cluster, n.Approval)
	case n.Episode != 0:
		return cluster + "/alerts?a=" + strconv.FormatInt(n.Episode, 10)
	}
	return cluster + "/alerts"
}
