// Package alerts follows the problems of the diagnosis over time and notifies
// the ones that last: an alert is a problem already diagnosed, a minimal
// duration and a channel, not a language of rules. One alert stands for one
// problem of the home screen, a lost machine being one line and not thousands.
package alerts

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/store"
)

// Phases of a notification.
const (
	PhaseStart = "start"
	PhaseEnd   = "end"
	// PhaseComment follows a start: the assistant's comment on the alert.
	PhaseComment = "comment"
	// PhaseEvent is the notification of an event of the journal that a rule of alerts.events
	// watches: sent once, with no alert behind it, so no end and no comment (events.go).
	PhaseEvent = "event"
)

// Channels of a notification.
const (
	ChannelWebhook = "webhook"
	ChannelMail    = "mail"
)

const (
	// system is the author of what the engine writes in the journal.
	system = "koncierge"
	// PollEvery is how often the outbox is read.
	PollEvery = 5 * time.Second
	// maxTries gives up on a notification after about a day of a channel down.
	maxTries = 30
	// MaxTries is maxTries for the page of the sends.
	MaxTries = maxTries
	// duePage is how many notifications of a channel are read at a time.
	duePage = 100
	// channelBudget is how long a channel sends in a round; the rest waits for the next one.
	channelBudget = 60 * time.Second
	// bypassEvery spaces what is sent without the database.
	bypassEvery = time.Hour
	// episodeKeep is how long a closed episode stays in the database, and pruneEvery how often the
	// older ones are forgotten.
	episodeKeep = 365 * 24 * time.Hour
	pruneEvery  = 24 * time.Hour
)

// retryDelay spaces the tries of a channel that does not answer.
func retryDelay(tries int) time.Duration {
	return min(time.Hour, 30*time.Second<<min(tries, 7))
}

// WasLinked names the root that a released alert coincided with, and says whether that root is over.
type WasLinked struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Subject string `json:"subject,omitempty"`
	Ended   bool   `json:"ended"`
}

// Notification is what a channel receives.
type Notification struct {
	Cluster  string   `json:"cluster"`
	ID       string   `json:"id"`
	Kind     string   `json:"kind"`
	Severity string   `json:"severity"`
	Subject  string   `json:"subject,omitempty"`
	Phase    string   `json:"phase"`
	Since    int64    `json:"since"`
	At       int64    `json:"at"`
	Total    int      `json:"total"`
	Items    []string `json:"items,omitempty"`
	// Objects is, for a batch of events, the number of distinct objects it is about (Total counts the
	// events); absent for the others and for a message queued before it existed.
	Objects int `json:"objects,omitempty"`
	// Episode is the number of the opening of the alert that the phase is about (a-<n> on the page).
	Episode int64 `json:"episode,omitempty"`
	// Link is the address of the page that the message is about (alerts.notify.public_url and a path);
	// absent when no public address is set.
	Link string `json:"link,omitempty"`
	// Alerts are those that a reminder names (remind.go); its Total is their number.
	Alerts []ReminderAlert `json:"alerts,omitempty"`
	// WasLinked is on the start of a linked alert that was held back and is released: the root it coincided with.
	WasLinked *WasLinked `json:"was_linked,omitempty"`
	// Approval is what a message of phase approval says of a request (approvals.go).
	Approval *ApprovalInfo `json:"approval,omitempty"`
	// gate is the severity that the least severity of a channel is judged on, when it is not Severity: the
	// worst that the alert ever told, for its end and its comment. Used when the message is queued only.
	gate string
	// Diagnosis is joined to a start, when it could be made in time; Comment
	// is what a comment phase says.
	Diagnosis *Diagnosis `json:"diagnosis,omitempty"`
	Comment   *Comment   `json:"comment,omitempty"`
	// Plain and Scope are, for a threshold that is crossed only, what the clear text says in place of the rule: the summary and
	// the figures in clear words, and the kind of object the rule counts (broker, host, group or topic).
	Plain *store.Plain `json:"plain,omitempty"`
	Scope string       `json:"scope,omitempty"`

	// The notification of a phase event (events.go): ID is event:<rule>, Subject the rule, Since
	// the date of the first event (ms), Total their number and Items the first objects.
	Rule       string   `json:"rule,omitempty"`
	EventTypes []string `json:"event_types,omitempty"`
	Last       int64    `json:"last,omitempty"` // the date of the last event
	By         string   `json:"by,omitempty"`   // koncierge or outside, when the events agree on it
	Lang       string   `json:"lang,omitempty"` // the language of the line, en or fr

	// Digest is what a digest says (digest.go).
	Digest *Digest `json:"digest,omitempty"`
}

// more is the number of objects that Items does not name.
func (n Notification) more() int {
	if n.Objects > 0 {
		return n.Objects - len(n.Items)
	}
	return n.Total - len(n.Items)
}

// Headline is the line of a notification, for people: what, where, how many.
func (n Notification) Headline() string {
	if n.Phase == PhaseDigest {
		return n.digestHeadline()
	}
	if n.Phase == PhaseEvent {
		return n.eventLine()
	}
	if n.Phase == PhaseReminder {
		return n.reminderHeadline()
	}
	if n.Phase == PhaseTrial {
		return trialHeadline(n.At)
	}
	if n.Phase == PhaseApproval && n.Approval != nil {
		return n.Approval.line()
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[%s] %s: %s", n.Severity, n.Cluster, n.Kind)
	if n.Subject != "" {
		b.WriteString(" " + n.Subject)
	}
	if n.Phase == PhaseEnd {
		b.WriteString(" is over")
	}
	if len(n.Items) > 0 {
		fmt.Fprintf(&b, " (%s", strings.Join(n.Items, ", "))
		if n.Total > len(n.Items) {
			fmt.Fprintf(&b, " and %d more", n.Total-len(n.Items))
		}
		b.WriteString(")")
	}
	if n.Phase == PhaseComment {
		b.WriteString(", assistant comment")
	}
	return b.String()
}

// Text is the headline, then what follows it: the diagnosis of a start, one
// line and a line for each figure, or the comment of the assistant.
func (n Notification) Text() string {
	var b strings.Builder
	b.WriteString(n.body())
	if n.Link != "" {
		b.WriteString("\n" + n.Link)
	}
	return b.String()
}

// body is the text of a notification before its link.
func (n Notification) body() string {
	var b strings.Builder
	b.WriteString(n.Headline())
	if n.Phase == PhaseDigest {
		b.WriteString(n.digestBody())
	}
	if n.Phase == PhaseReminder {
		b.WriteString(n.reminderBody())
	}
	if n.Phase == PhaseApproval {
		if more := strings.TrimPrefix(n.approvalText(), n.Headline()); more != "" {
			b.WriteString(more)
		}
	}
	if c := n.Comment; n.Phase == PhaseComment && c != nil {
		fmt.Fprintf(&b, "\nAssistant · %s: %s", c.Model, c.Text)
	}
	if w := n.WasLinked; w != nil && n.Phase == PhaseStart {
		fmt.Fprintf(&b, "\nCoincided with %s", strings.TrimSpace(w.Kind+" "+w.Subject))
		if w.Ended {
			b.WriteString(", which is over")
		}
	}
	if d := n.Diagnosis; d != nil && n.Phase == PhaseStart {
		if d.Summary != "" {
			b.WriteString("\n" + d.Summary)
		}
		for _, f := range d.Facts {
			fmt.Fprintf(&b, "\n- %s: %s", f.Label, f.Value)
		}
	}
	return b.String()
}

// SetMeasures gives the engine the figures of the alerts, for each episode to keep the worst. Call it before Run.
func (e *Engine) SetMeasures(f func(cluster, alert string) []byte) { e.measures = f }

// Engine follows the problems and sends what they call for.
type Engine struct {
	keepRemoved atomic.Bool
	cfg         config.Alerts
	st          *store.Store
	clk         clock.Clock
	log         *slog.Logger
	send        map[string]func(context.Context, Notification) error

	// team is what the teams of the configuration give: replaced as a whole by SetTeams, which may be
	// called while the engine runs (see teamSet).
	team atomic.Pointer[teamSet]
	// minDuration is alerts.min_duration in ms, which SetMinDuration may change while the engine runs.
	minDuration atomic.Int64
	// notify is alerts.notify, which SetNotify may replace while the engine runs (notify.go).
	notify atomic.Pointer[notifySet]

	lang      string    // the language of the lines of the events, en (or none) or fr
	diagnoser Diagnoser // nil: alerts carry no diagnosis
	// measures gives the figures of the objects of an alert as JSON, the worst first; nil: none are kept.
	measures func(cluster, alert string) []byte
	comments *commenting

	// cutHolder is what is cut by environment and by rule (cut.go).
	cutHolder

	// expectedHolder is what an operation declared on a cluster expects (expected.go).
	expectedHolder

	mu       sync.Mutex
	bypassed map[string]time.Time // last Bypass by cluster
	// restarted is, by cluster, the start of this run until the first pass after it has judged the alerts (Restart).
	restarted map[string]restart
	// started is, by cluster, the start of this run: no alert closes before the usual wait and the time to judge
	// its problem again have passed since then.
	started map[string]int64
}

// restart is a start of Koncierge: when it came (0: at the first pass), the last pass known before it, and whether the stop was
// long enough to hide the end of a problem.
type restart struct {
	at, last int64
	long     bool
}

// judgeAgain is how long Koncierge needs, once it runs again, to judge a problem of a kind anew: the memory it judges on
// (members_unbalanced reads 30 minutes, leaders_not_preferred 10), five minutes for the others.
func judgeAgain(kind string) int64 {
	switch kind {
	case diag.KindMembersUnbalanced:
		return (30 * time.Minute).Milliseconds()
	case diag.KindLeadersNotPreferred:
		return (10 * time.Minute).Milliseconds()
	}
	return (5 * time.Minute).Milliseconds()
}

// Resume tells the engine that Koncierge was stopped from from (ms, the last pass known) up to now: what ended meanwhile is closed at
// the last pass that saw it, as an end that is not known, when the next complete pass of the cluster finds it gone.
func (e *Engine) Resume(cluster string, from int64) { e.Restart(cluster, 0, from, true) }

// Restart tells the engine that Koncierge started at at (ms; 0 for the first pass), the last pass known being last. Whatever the
// stop, no alert closes before its usual wait and the time to judge its problem again have passed since the start; if the stop was
// long, the end of what is gone is not known, and is dated at the last pass that saw it.
func (e *Engine) Restart(cluster string, at, last int64, long bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.restarted == nil {
		e.restarted = map[string]restart{}
	}
	e.restarted[cluster] = restart{at, last, long}
}

// takeRestart gives and forgets the Restart of the cluster, and keeps its start for the wait of the alerts.
func (e *Engine) takeRestart(cluster string, now int64) (restart, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r, ok := e.restarted[cluster]
	delete(e.restarted, cluster)
	if ok {
		if r.at == 0 {
			r.at = now
		}
		if e.started == nil {
			e.started = map[string]int64{}
		}
		e.started[cluster] = r.at
	}
	return r, ok
}

// startOf gives the start of this run for the cluster, 0 for none known.
func (e *Engine) startOf(cluster string) int64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.started[cluster]
}

// New builds an engine; nothing is sent until Run.
func New(cfg config.Alerts, st *store.Store, clk clock.Clock, log *slog.Logger) *Engine {
	e := &Engine{cfg: cfg, st: st, clk: clk, log: log, send: map[string]func(context.Context, Notification) error{}, bypassed: map[string]time.Time{}}
	e.minDuration.Store(cfg.MinDuration.Milliseconds())
	e.cuts.Store(&cutSet{shipped: slices.Clone(cfg.Shipped)})
	e.SetNotify(cfg.Notify)
	if cfg.Webhook.URL != "" {
		e.send[ChannelWebhook] = e.webhook
	}
	if cfg.Mail.Addr != "" {
		e.send[ChannelMail] = e.mail
	}
	return e
}

// KeepRemoved says that the channels in force are not those of the settings: what waits for the others stays.
func (e *Engine) KeepRemoved() { e.keepRemoved.Store(true) }

// global lists the channels of alerts, which every notification goes to.
func (e *Engine) global() []string {
	out := make([]string, 0, len(e.send))
	for _, ch := range []string{ChannelWebhook, ChannelMail} {
		if e.send[ch] != nil {
			out = append(out, ch)
		}
	}
	return out
}

// teamSet is the teams of the engine and what goes with them: the channels they name, which send. It is
// never changed once it is published: SetTeams replaces it whole, so that a delivery that is under way
// reads one set or the other, never a mixture.
type teamSet struct {
	teams    *model.Teams // nil: no team
	channels []string     // the channels of the teams, in the order of the file
	send     map[string]func(context.Context, Notification) error
	dest     map[string]string            // where each channel goes, with no secret (Engine.Destination)
	files    map[string]map[string]string // the header files of the webhook of each team: name to path (Engine.HeaderFiles)
	to       map[string][]string          // the recipients of the mail channel of each team (Engine.MailRecipients)
}

// teamsNow is the teams in force.
func (e *Engine) teamsNow() *teamSet {
	if ts := e.team.Load(); ts != nil {
		return ts
	}
	return &teamSet{}
}

// sender gives what sends on a channel: a global one, or that of a team; nil for a channel that is not
// (or no longer) configured.
func (e *Engine) sender(ch string) func(context.Context, Notification) error {
	if f := e.send[ch]; f != nil {
		return f
	}
	return e.teamsNow().send[ch]
}

// Channels lists the channels configured: the global ones, then those of the
// teams, named team:<team>:webhook and team:<team>:mail.
func (e *Engine) Channels() []string {
	return append(e.global(), e.teamsNow().channels...)
}

// SetTeams has the alerts that touch the topics or the groups of a team go to
// its channels too, on top of the global ones. It may be called while the engine
// runs: the next delivery and the next alert read the new teams.
// A team's channel is named by the team, so that what waits in the outbox
// finds it again after a restart; one that left the configuration is dropped
// with its notifications, as a global channel is.
func (e *Engine) SetTeams(cfg []config.Team) {
	ts := &teamSet{teams: model.NewTeams(cfg), send: map[string]func(context.Context, Notification) error{}, dest: map[string]string{}, files: map[string]map[string]string{}, to: map[string][]string{}}
	for _, tm := range cfg {
		if tm.Webhook.URL != "" {
			ch := TeamChannel(tm.Name, ChannelWebhook)
			ts.send[ch] = func(ctx context.Context, n Notification) error {
				return e.postTyped(ctx, ch, tm.Webhook.URL, tm.Webhook.Headers, n)
			}
			ts.dest[ch] = hostOf(tm.Webhook.URL)
			ts.files[ch] = tm.Webhook.HeaderFiles
			ts.channels = append(ts.channels, ch)
		}
		// The relay is global: a team only names who it writes to.
		if len(tm.Mail.To) > 0 && e.cfg.Mail.Addr != "" {
			ch := TeamChannel(tm.Name, ChannelMail)
			ts.send[ch] = func(ctx context.Context, n Notification) error { return e.sendMail(ctx, tm.Mail.To, n) }
			ts.dest[ch] = strings.Join(tm.Mail.To, ", ")
			ts.to[ch] = append([]string(nil), tm.Mail.To...)
			ts.channels = append(ts.channels, ch)
		}
	}
	e.team.Store(ts)
}

// SetMinDuration changes how long a problem lasts before it is notified (alerts.min_duration), while the
// engine runs.
func (e *Engine) SetMinDuration(d time.Duration) { e.minDuration.Store(d.Milliseconds()) }

// MinDuration is how long a problem lasts before it is an alert (alerts.min_duration).
func (e *Engine) MinDuration() time.Duration {
	return time.Duration(e.minDuration.Load()) * time.Millisecond
}

// Destination says where a channel goes, with no secret: the host of a webhook (never its path or its
// query, which hold the token), the recipients of a mail. Empty for a channel that is not configured.
func (e *Engine) Destination(channel string) string {
	switch channel {
	case ChannelWebhook:
		if e.send[ChannelWebhook] != nil {
			return hostOf(e.cfg.Webhook.URL)
		}
	case ChannelMail:
		if e.send[ChannelMail] != nil {
			return strings.Join(e.cfg.Mail.To, ", ")
		}
	}
	return e.teamsNow().dest[channel]
}

// HeaderFiles gives the headers that a webhook channel sends, by name, with the path of the file that holds
// each value (never the value). Nothing for a channel that has none.
func (e *Engine) HeaderFiles(channel string) map[string]string {
	if channel == ChannelWebhook {
		return e.cfg.Webhook.HeaderFiles
	}
	return e.teamsNow().files[channel]
}

// hostOf is the host (and port) of an address, "" when it has none.
func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Host
}

// TeamChannel names the channel of a team: kind is ChannelWebhook or ChannelMail.
func TeamChannel(team, kind string) string { return "team:" + team + ":" + kind }

// owners names the teams that own an object of a kind of alert.
func (ts *teamSet) owners(kind string, items []string) map[string]bool {
	owned := map[string]bool{}
	for _, name := range items {
		switch diag.ItemsOf(kind) {
		case diag.ItemsTopics:
			owned[ts.teams.Topic(name)] = true
		case diag.ItemsGroups:
			owned[ts.teams.Group(name)] = true
		}
	}
	return owned
}

// hear gives the teams that heard an alert once its objects are told: those
// that heard it before, and those that own one of its objects. Owning are the
// teams that the diagnosis found among all of them, the list of the alert being cut.
func (e *Engine) hear(a *store.Alert, owning []string) []string {
	ts := e.teamsNow()
	if len(ts.channels) == 0 {
		return a.Told.Teams
	}
	owned := ts.owners(a.Kind, a.Items)
	for _, name := range owning {
		owned[name] = true
	}
	out := slices.Clone(a.Told.Teams)
	for _, name := range ts.teams.Names() {
		if owned[name] && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// channelsFor lists the channels a notification goes to: the global ones, and
// those of each team that owns an object it is about or that heard the start of
// its alert, in the order of the file. A team that heard a start hears its end,
// even when the objects it owns are no longer among those the alert shows.
func (e *Engine) channelsFor(n Notification, heard []string) []string {
	out := e.global()
	ts := e.teamsNow()
	if len(ts.channels) > 0 {
		out = e.withTeams(out, ts, n, heard)
	}
	// A channel hears what is as severe as its least severity: the start by the severity of the alert,
	// what follows it by the worst that was told.
	gate := cmp.Or(n.gate, n.Severity)
	return slices.DeleteFunc(out, func(ch string) bool { return !e.hears(ch, gate) })
}

// withTeams adds the channels of the teams that hear a notification to the global ones.
func (e *Engine) withTeams(out []string, ts *teamSet, n Notification, heard []string) []string {
	owned := ts.owners(n.Kind, n.Items)
	for _, name := range heard {
		owned[name] = true
	}
	for _, name := range ts.teams.Names() {
		if !owned[name] {
			continue
		}
		for _, kind := range []string{ChannelWebhook, ChannelMail} {
			if ch := TeamChannel(name, kind); ts.send[ch] != nil {
				out = append(out, ch)
			}
		}
	}
	return out
}

// silenced says whether a silence covers an issue: all of the cluster, its
// kind, its subject, or each of its objects.
func silenced(silences []store.Silence, kind, subject string, items []string, total int) bool {
	_, ok := CoveredBy(silences, kind, subject, items, total)
	return ok
}

// Silenced says whether a silence covers an alert: the page marks those that are.
func Silenced(silences []store.Silence, kind, subject string, items []string, total int) bool {
	return silenced(silences, kind, subject, items, total)
}

// unmeasuredOf says how many of the objects an issue lists are no longer measured, whether all of the alert's objects
// are so (the list is the whole of them), and the date of the last measure among them (0 when not known).
func unmeasuredOf(iss *diag.Issue) (n int, all bool, at int64) {
	for _, it := range iss.Items {
		if it.Unmeasured {
			n++
			at = max(at, it.MeasuredAt)
		}
	}
	return n, n > 0 && n == len(iss.Items) && iss.Total == len(iss.Items), at
}

func itemNames(iss *diag.Issue) []string {
	out := make([]string, len(iss.Items))
	for i := range iss.Items {
		out[i] = iss.Items[i].Name
	}
	return out
}

// grew says whether an alert shows more than was told: a higher severity or one
// more object. A list cut short shows its biggest objects, not the newest: only
// its total can tell.
func grew(a *store.Alert) bool {
	if diag.Worse(a.Severity, a.Told.Severity) || a.Total > a.Told.Total {
		return true
	}
	if a.Total > len(a.Items) {
		return false
	}
	for _, name := range a.Items {
		if !slices.Contains(a.Told.Items, name) {
			return true
		}
	}
	return false
}

// maxTold bounds the objects remembered as told: an alert that lasts on a
// cluster that moves would otherwise keep every object it ever showed.
const maxTold = 200

// told adds what an alert shows to what was told. Nothing leaves it while the
// alert lasts, but the oldest past maxTold: an object going on and off does not
// ring at each return.
func told(a *store.Alert) store.Told {
	t := store.Told{Severity: a.Told.Severity, Total: max(a.Total, a.Told.Total), Items: slices.Clone(a.Told.Items), Teams: slices.Clone(a.Told.Teams)}
	if t.Severity == "" || diag.Worse(a.Severity, t.Severity) {
		t.Severity = a.Severity
	}
	for _, name := range a.Items {
		if !slices.Contains(t.Items, name) {
			t.Items = append(t.Items, name)
		}
	}
	if extra := len(t.Items) - maxTold; extra > 0 {
		t.Items = slices.Delete(t.Items, 0, extra)
	}
	return t
}

// waitOf is how long a problem of a kind must last to be notified, and be gone to be told over:
// the minimal duration of the alerts, except for a threshold of the operators (rule_crossed),
// whose rule has a duration of its own, both ways, that the minimal one would be added to.
func (e *Engine) waitOf(kind string) int64 {
	if kind == diag.KindRuleCrossed {
		return 0
	}
	return e.minDuration.Load()
}

// Notified lists the alerts of a kind that a cluster has and whose start was sent: the ones whose
// end is still to tell. A restart reads them back, where the engine holds nothing in memory.
func (e *Engine) Notified(ctx context.Context, cluster, kind string) ([]store.Alert, error) {
	known, err := e.st.Alerts(ctx, cluster)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(known, func(a store.Alert) bool { return a.Kind != kind || a.Notified == 0 }), nil
}

// Observe compares the problems of a cluster with the alerts it has: one
// that has lasted is notified, one that grew and stayed so is notified again,
// one gone for as long has its end notified. All wait, so that a problem going
// on and off does not ring at each capture.
// Without complete, what is not listed is unknown: it stays as it is, as do the alerts of the kinds of unjudged, which
// this reading cannot judge.
func (e *Engine) Observe(ctx context.Context, cluster string, issues []diag.Issue, complete bool, unjudged ...string) error {
	now := e.clk.Now().UnixMilli()
	waitOf := e.waitOf
	known, err := e.st.Alerts(ctx, cluster)
	if err != nil {
		return err
	}
	silences, err := e.st.Silences(ctx, cluster, now)
	if err != nil {
		return err
	}
	byID := make(map[string]*store.Alert, len(known))
	for i := range known {
		byID[known[i].ID] = &known[i]
	}
	seen := make(map[string]bool, len(issues))
	// The diagnoses of one reading share a time: the alerts after it leave bare.
	dctx, stop := context.WithTimeout(ctx, diagnoseRound)
	defer stop()
	for _, i := range rounds(issues) {
		iss := &issues[i]
		// A rule that a hot change took out (or cut here) after the pass that made this problem is not followed in
		// the set in force now: its start would announce a rule that no longer exists. Its alert, if any, goes in the
		// loop below, without a word.
		if slices.Contains(e.cfg.Exclude, iss.Kind) || e.cutKind(cluster, iss.Kind) || e.ruleDropped(cluster, iss) {
			continue
		}
		seen[iss.ID] = true
		a := byID[iss.ID]
		if a == nil {
			a = &store.Alert{Cluster: cluster, ID: iss.ID, Kind: iss.Kind, Since: now}
			byID[a.ID] = a
		}
		// The instant of a return, however short the absence, judged against the window of the root whenever it is released.
		if a.Gone != 0 && a.Notified != 0 && a.Link.Root != "" {
			a.Link.At = now
		}
		a.Severity, a.Subject, a.Items, a.Total, a.Gone = iss.Severity, iss.Subject, itemNames(iss), iss.Total, 0
		since := a.Since
		if a.Notified != 0 {
			switch {
			case !grew(a):
				a.Worse = 0
			case a.Worse == 0:
				a.Worse = now
			}
			since = a.Worse
		}
		// What ties it to a root is judged when it opens, or when it grows: nothing is held back yet. An alert sent before its root
		// was announced (the root waits longer) is marked as soon as the root is, if it opened in the window: sent stays sent (D14).
		if diag.ClassOf(iss.Kind) != diag.LinkRoot && (a.Notified == 0 || a.Link.Root == "") {
			if a.Link, err = e.link(ctx, iss, a, since, byID, seen); err != nil {
				return err
			}
			if a.Link.Root == "" && a.Notified != 0 && since != a.Since {
				if a.Link, err = e.link(ctx, iss, a, a.Since, byID, seen); err != nil {
					return err
				}
			}
		}
		// Seen and Stop hold whatever the link says: link() hands back a bare link.
		a.Link.Seen, a.Link.Stop = now, 0
		a.Link.Mute, a.Link.MuteAll, a.Link.MuteAt = unmeasuredOf(iss)
		// An alert that an operation declared on the cluster expects keeps its episode and its line, and sends nothing: only one that
		// nobody heard of is expected, so that who heard a start hears its end (expected.go).
		expected := a.Notified == 0 && e.expects(cluster, iss, issues)
		confirmed := since != 0 && now-since >= waitOf(iss.Kind) && !silenced(silences, a.Kind, a.Subject, a.Items, a.Total) && !expected
		first := a.Notified == 0
		// An alert that lasted has an episode, under a silence as well: a silence quiets the channels,
		// not the page. Played at each cycle, it also gives one to an alert that an older version opened.
		var episode int64
		if a.Since != 0 && now-a.Since >= waitOf(iss.Kind) {
			if episode, err = e.st.EnsureEpisode(ctx, *a); err != nil {
				return err
			}
			if e.measures != nil {
				now := e.measures(cluster, a.ID)
				if err := e.st.KeepMeasures(ctx, episode, func(old []byte) []byte { return diag.WorstMeasures(old, now) }); err != nil {
					return err
				}
			}
		}
		if confirmed {
			// A diagnosis that did not come does not take the place of the one an
			// earlier start had, and is not sent: the figures of that one are old.
			var fresh *Diagnosis
			if d := e.diagnose(dctx, cluster, iss); d != nil {
				if !d.Unavailable {
					fresh = d
				}
				if fresh != nil || a.Diagnosis == nil {
					a.Diagnosis = d
				}
			}
			n, heard := e.announce(a, PhaseStart, now, fresh, iss.Teams)
			n.Episode = episode
			toldBefore := a.Told
			toldSeverity := a.Told.Severity
			a.Notified, a.Told, a.Worse = now, told(a), 0
			a.Told.Teams = e.hear(a, iss.Teams)
			// The alert is written with its message, or neither is: a stop between
			// the two would send the start again.
			channels, payload, err := e.outbox(n, heard)
			if diag.ClassOf(iss.Kind) == diag.LinkRoot {
				inherit(a, iss, byID, seen)
				rootStart(a, iss, channels)
			}
			// The first start of a linked alert is held back from the channels where its root's start stands; a growth
			// too, from the channels of the root its new objects touch. A start queued on a channel frees it.
			if err == nil {
				channels, err = e.holdStart(ctx, iss, a, first, &growth{at: since, told: toldSeverity, before: toldBefore}, channels, byID, seen, silences)
			}
			if err == nil {
				err = e.st.NotifyAlert(ctx, *a, channels, payload, n.At)
			}
			if err != nil {
				return err
			}
		} else if err := e.st.PutAlert(ctx, *a); err != nil {
			return err
		}
		// The comment is asked once, for the alert as it opens, once its row holds
		// the diagnosis it is about.
		if confirmed && first {
			e.askComment(ctx, a)
		}
	}
	if !complete {
		return e.release(ctx, cluster, now, silences)
	}
	byIssue := make(map[string]*diag.Issue, len(issues))
	for i := range issues {
		byIssue[issues[i].ID] = &issues[i]
	}
	e.forgetExpected(cluster, seen)
	restarted, justRestarted := e.takeRestart(cluster, now)
	started := e.startOf(cluster)
	if err := e.succeed(ctx, cluster, now, issues, byID, seen, silences); err != nil {
		return err
	}
	for i := range known {
		a := &known[i]
		if seen[a.ID] {
			continue
		}
		// What the stop teaches holds for every alert that this start has not seen yet, whether this pass can judge it
		// or not: its end, when it comes, is no closer than the last pass that saw the problem.
		if justRestarted && restarted.long && a.Notified != 0 && a.Gone == 0 && a.Link.Stop == 0 && a.Kind != diag.KindRuleCrossed && !e.cutAlert(*a) {
			if a.Link.Stop = cmp.Or(a.Link.Seen, restarted.last); a.Link.Stop != 0 {
				if err := e.st.PutAlert(ctx, *a); err != nil {
					return err
				}
			}
		}
		if slices.Contains(unjudged, a.Kind) {
			continue
		}
		judging := started != 0 && a.Kind != diag.KindRuleCrossed && now-started < waitOf(a.Kind)+judgeAgain(a.Kind)
		switch {
		case e.cutAlert(*a): // its problem is cut here: it goes without a word, its end included
			_, err = e.st.RetireAlert(ctx, cluster, a.ID)
		case a.Notified == 0: // nobody heard of it
			err = e.st.DeleteAlert(ctx, cluster, a.ID)
		case justRestarted && a.Gone == 0 && a.Kind != diag.KindRuleCrossed && !silenced(silences, a.Kind, a.Subject, a.Items, a.Total):
			// Koncierge started again, and the first pass lacks the readings to judge the problem again (a growth wants eight):
			// the absence is noted, and the end waits as long as the problem takes to be judged. After a long stop its end is
			// somewhere in it, known no closer than the last pass that saw the problem.
			a.Gone = now
			err = e.st.PutAlert(ctx, *a)
		case a.Gone == 0 && (waitOf(a.Kind) > 0 || judging):
			a.Gone = now
			err = e.st.PutAlert(ctx, *a)
		case judging:
			// Gone since before the start, or since its first pass: not told before the problem could be judged again.
		case a.Link.Stop != 0 && now-a.Gone >= waitOf(a.Kind) && !silenced(silences, a.Kind, a.Subject, a.Items, a.Total):
			a.Gone = a.Link.Stop
			a.Link.Stop = 0
			if err = e.st.PutAlert(ctx, *a); err == nil {
				err = e.endAs(ctx, a, now, store.ClosedByEndUnknown)
			}
		case now-a.Gone >= waitOf(a.Kind) && !silenced(silences, a.Kind, a.Subject, a.Items, a.Total):
			// Under a silence the end waits for its date: who heard the start hears it.
			err = e.end(ctx, a, now)
		}
		if err != nil {
			return err
		}
	}
	return e.releaseSeen(ctx, cluster, now, silences, byIssue)
}

// rounds gives the order in which the problems of a reading are seen: the roots first (a lost rack, machine or broker, a broker
// set aside), then the rest, each in the order it came. A root that comes after other problems (broker_fenced is a warning)
// is seen, and its channels fixed, before the problems that coincide with it.
func rounds(issues []diag.Issue) []int {
	order := make([]int, 0, len(issues))
	for i := range issues {
		if diag.ClassOf(issues[i].Kind) == diag.LinkRoot {
			order = append(order, i)
		}
	}
	for i := range issues {
		if diag.ClassOf(issues[i].Kind) != diag.LinkRoot {
			order = append(order, i)
		}
	}
	return order
}

// Bypass sends a problem at once, without the database: on a full disk the
// outbox cannot hold it, and that is when it matters. Once per bypassEvery and
// cluster, kept in memory, since nothing else can be written.
func (e *Engine) Bypass(ctx context.Context, cluster string, iss diag.Issue) {
	now := e.clk.Now()
	e.mu.Lock()
	if last, ok := e.bypassed[cluster]; ok && now.Sub(last) < bypassEvery {
		e.mu.Unlock()
		return
	}
	e.bypassed[cluster] = now
	e.mu.Unlock()
	n := Notification{Cluster: cluster, ID: iss.ID, Kind: iss.Kind, Severity: iss.Severity, Subject: iss.Subject, Phase: PhaseStart, Since: now.UnixMilli(), At: now.UnixMilli(), Total: iss.Total}
	n.Link = e.linkOf(n)
	for _, ch := range e.global() {
		if err := e.send[ch](ctx, n); err != nil {
			e.log.Warn("alerts: not sent", "channel", ch, "alert", n.ID, "err", err)
		}
	}
}

// announce gives the notification of a phase of an alert, and the teams that hear it
// on top of those of the objects it shows. Journaled with the alert (Store.NotifyAlert,
// NotifyEnd) and queued on every channel, it is what the export reads, so a phase is
// kept when no channel is configured; the outbox forgets a notification once it is sent.
func (e *Engine) announce(a *store.Alert, phase string, now int64, d *Diagnosis, owning []string) (Notification, []string) {
	n := Notification{Cluster: a.Cluster, ID: a.ID, Kind: a.Kind, Severity: a.Severity, Subject: a.Subject, Phase: phase, Since: a.Since, At: now, Total: a.Total, Items: a.Items}
	n.Diagnosis = d
	if a.Kind == "rule_crossed" {
		src := a.Diagnosis
		if d != nil {
			n.Plain, src = d.Plain, d
		}
		n.Scope = scopeOf(src)
	}
	// A start goes to the teams of the objects it shows, and to those that the
	// diagnosis found among all of them; what follows it goes to every team that
	// heard it.
	if phase == PhaseStart {
		return n, owning
	}
	// What follows a start is told to the channels that the worst severity already told passes: a severity
	// that the alert showed since, and that no message said, opens nothing for a channel that heard no start.
	n.gate = a.Told.Severity
	return n, a.Told.Teams
}

// scopeOf is the kind of object a threshold counts, from the screen its figures link to: /g/ group, /b/ broker, /t/ topic, /m/ host.
// A machine only when the figure is named by the machine itself: a measure by mount point or by device counts mounts.
func scopeOf(d *Diagnosis) string {
	if d == nil {
		return ""
	}
	for _, f := range d.Facts {
		parts := strings.SplitN(f.Link, "/", 5) // "", c, cluster, g, name
		if len(parts) < 5 || parts[1] != "c" {
			continue
		}
		switch parts[3] {
		case "g":
			return "group"
		case "b":
			return "broker"
		case "t":
			return "topic"
		case "m":
			if name, err := url.PathUnescape(parts[4]); err == nil && name == f.Label {
				return "host"
			}
			return ""
		}
	}
	return ""
}

// worstOf gives the worse of two severities; an empty one is no severity.
func worstOf(a, b string) string {
	if a == "" || (b != "" && diag.Worse(b, a)) {
		return b
	}
	return a
}

// end tells the end of an alert and forgets it, in one transaction.
func (e *Engine) end(ctx context.Context, a *store.Alert, now int64) error {
	return e.endAs(ctx, a, now, "")
}

// endAs is end, the episode saying how it closed.
func (e *Engine) endAs(ctx context.Context, a *store.Alert, now int64, closedBy string) error {
	n, heard := e.announce(a, PhaseEnd, now, nil, nil)
	n.Episode, _ = e.st.EpisodeOf(ctx, a.Cluster, a.ID)
	channels, payload, err := e.outbox(n, heard)
	if err != nil {
		return err
	}
	// A channel that heard no start of it (Held) hears no end.
	channels = withoutHeld(channels, a.Link.Held)
	return e.st.NotifyEndAs(ctx, a.Cluster, a.ID, channels, payload, n.At, closedBy)
}

// outbox gives the channels that a notification goes to and its payload: the teams
// that heard the start of its alert, on top of those it is about, hear it too.
func (e *Engine) outbox(n Notification, heard []string) (channels []string, payload []byte, err error) {
	n.Link = e.linkOf(n)
	payload, err = json.Marshal(n)
	if err != nil {
		return nil, nil, err
	}
	return e.channelsFor(n, heard), payload, nil
}

// queue journals a notification and has every channel send it.
func (e *Engine) queue(ctx context.Context, n Notification, heard []string) error {
	channels, payload, err := e.outbox(n, heard)
	if err != nil {
		return err
	}
	return e.st.Notify(ctx, n.Cluster, channels, payload, n.At)
}

// Run sends what is due until ctx ends. What waits stays in the database: a
// restart picks it up.
func (e *Engine) Run(ctx context.Context) {
	// The comments being written when the last process stopped will never be, even
	// when this one writes none.
	if err := e.st.ClearPendingComments(ctx); err != nil {
		e.log.Error("alerts: comments", "err", err)
	}
	if e.comments != nil {
		done := make(chan struct{})
		go func() {
			defer close(done)
			e.writeComments(ctx)
		}()
		defer func() { <-done }()
	}
	var pruned time.Time
	nextRemind := e.clk.Now().Add(remindEvery) // the first look is a minute after the start, after a cycle of the follow-up
	for {
		e.Deliver(ctx)
		if now := e.clk.Now(); !now.Before(nextRemind) {
			nextRemind = now.Add(remindEvery)
			e.Remind(ctx)
		}
		if now := e.clk.Now(); now.Sub(pruned) >= pruneEvery {
			pruned = now
			if _, err := e.st.PruneEpisodes(ctx, now.Add(-episodeKeep).UnixMilli()); err != nil {
				e.log.Error("alerts: episodes", "err", err)
			}
			if _, err := e.st.PruneSentHours(ctx, now.Add(-episodeKeep).UnixMilli()); err != nil {
				e.log.Error("alerts: sent count", "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-e.clk.After(PollEvery):
		}
	}
}

// unreachable says that a channel did not answer, past its timeout or before
// a connection: its next tries in the round would only wait as long.
func unreachable(err error) bool {
	var ne net.Error
	return errors.Is(err, context.DeadlineExceeded) || errors.As(err, &ne)
}

// recordDelivery notes what a send of a message of an episode came to, for the page: a message with no
// episode (an event) is not noted. It never fails the send.
func (e *Engine) recordDelivery(ctx context.Context, n Notification, channel string, at int64, class string) {
	for _, id := range n.Episodes() {
		if err := e.st.RecordDelivery(ctx, id, channel, at, class); err != nil {
			e.log.Error("alerts: delivery", "channel", channel, "err", err)
		}
	}
}

// lost says what a message that is given up was, when no alert keeps its failure: "approval" or "event", with its
// title (its line without its start, which the cluster and the severity say elsewhere). A trial, and whatever an
// alert names, is not a message lost.
func (n Notification) lost() (kind, title string) {
	// A digest that carried events with its alerts loses the events too (its alerts are noted by their episodes, as they are
	// elsewhere): its title is made of the events alone, the first one and how many others.
	if d := n.Digest; n.Phase == PhaseDigest && d != nil && len(d.List) > 0 && len(d.Events) > 0 {
		title = fmt.Sprintf("%s %d", d.Events[0].Rule, d.Events[0].N)
		if more := len(d.Events) - 1; more > 0 {
			title += fmt.Sprintf(" and %d other%s", more, plural(more))
		}
		return "event", title
	}
	if len(n.Episodes()) > 0 {
		return "", ""
	}
	switch {
	case n.Phase == PhaseApproval:
		return "approval", n.Headline()
	case n.Phase == PhaseEvent:
		return "event", strings.TrimPrefix(n.Headline(), "["+n.Cluster+"] ")
	case n.Phase == PhaseDigest && n.Digest != nil && len(n.Digest.List) == 0 && len(n.Digest.Events) > 0:
		sev := n.Severity
		if sev == "" {
			sev = diag.Info
		}
		return "event", strings.TrimPrefix(n.Headline(), "["+sev+"] "+n.Cluster+": ")
	}
	return "", ""
}

// LostApproval is what the audit keeps of an approval request whose message was given up: enough to name it and open it.
type LostApproval struct {
	ID     int64  `json:"id"`
	State  string `json:"state"`
	Kind   string `json:"kind"`
	Target string `json:"target"`
	// Unknown: approved and run, but Kafka did not answer (see ApprovalInfo); absent when false.
	Unknown bool `json:"unknown,omitempty"`
}

// lostApproval names the request of a message of phase approval that is given up; nil for any other message.
func (n Notification) lostApproval() *LostApproval {
	if n.Phase != PhaseApproval || n.Approval == nil || len(n.Episodes()) > 0 {
		return nil
	}
	a := n.Approval
	return &LostApproval{ID: a.ID, State: a.State, Kind: cmp.Or(a.Gesture, a.Kind), Target: a.Target, Unknown: a.Unknown}
}

// Episodes lists the episodes a notification is about: its own, or those that a reminder names.
func (n Notification) Episodes() []int64 {
	if d := n.Digest; d != nil && n.Phase == PhaseDigest {
		var out []int64
		for _, a := range d.List {
			if a.Episode != 0 {
				out = append(out, a.Episode)
			}
		}
		return out
	}
	if n.Episode != 0 {
		return []int64{n.Episode}
	}
	var out []int64
	for _, a := range n.Alerts {
		out = append(out, a.Episode)
	}
	return out
}

// clearGivenUp clears the failure marked on the episodes that a reminder named when it was queued and no
// longer names when it leaves (all of them when nothing is left to say).
func (e *Engine) clearGivenUp(ctx context.Context, channel string, queued []int64, now Notification, ok bool) {
	var dropped []int64
	still := now.Episodes()
	for _, id := range queued {
		if !ok || !slices.Contains(still, id) {
			dropped = append(dropped, id)
		}
	}
	if err := e.st.ClearDeliveryErrors(ctx, channel, dropped); err != nil {
		e.log.Error("alerts: delivery", "channel", channel, "err", err)
	}
}

// recordReminders notes that a reminder reached a channel, for each alert it named.
func (e *Engine) recordReminders(ctx context.Context, n Notification, channel string, at int64) {
	if err := e.st.RecordReminders(ctx, channel, n.Episodes(), at); err != nil {
		e.log.Error("alerts: delivery", "channel", channel, "err", err)
	}
}

// Deliver sends what is due once. A channel down keeps its notification for
// later and says so in the journal, at the first failure and at the last; one
// that does not answer is not tried again in the round. A permanent failure
// is said and not tried again.
func (e *Engine) Deliver(ctx context.Context) {
	now := e.clk.Now()
	if err := e.st.ReplaceCapped(ctx, now.UnixMilli()); err != nil { // a severe start does not wait behind a start kept by the cap
		e.log.Error("alerts: cap", "err", err)
	}
	if !e.keepRemoved.Load() {
		e.dropRemoved(ctx)
	}
	noDigest := e.takeDigests(ctx, now)
	due, err := e.st.Due(ctx, now.UnixMilli(), duePage)
	if err != nil {
		e.log.Error("alerts: outbox", "err", err)
		return
	}
	byChannel := map[string][]store.Outgoing{}
	for _, o := range due {
		byChannel[o.Channel] = append(byChannel[o.Channel], o)
	}
	// Each channel goes in its own goroutine: one that is down or slow holds only itself. Order matters inside
	// a channel only.
	var wg sync.WaitGroup
	for ch, lines := range byChannel {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e.deliverChannel(ctx, ch, lines, now, noDigest)
		}()
	}
	wg.Wait()
}

// deliverChannel sends the lines due of one channel, oldest first, for at most channelBudget: what is left waits
// for the next round.
func (e *Engine) deliverChannel(ctx context.Context, channel string, lines []store.Outgoing, now time.Time, noDigest map[[2]string]bool) {
	started := e.clk.Now()
	held := map[string]bool{} // what failed in this round holds what follows it
	down := false             // the channel did not answer: each try would wait sendTimeout
	for _, o := range lines {
		if ctx.Err() != nil || e.clk.Now().Sub(started) >= channelBudget {
			return
		}
		var n Notification
		if err := json.Unmarshal(o.Payload, &n); err != nil {
			e.log.Error("alerts: payload", "id", o.ID, "err", err)
			e.sent(ctx, o.ID)
			continue
		}
		send := e.sender(o.Channel)
		if send == nil { // the channel left the configuration during the round: the next one says what it loses
			return
		}
		if n.Phase == PhaseDigest && (n.Digest == nil || len(n.Digest.List) == 0 && len(n.Digest.Events) == 0) {
			e.sent(ctx, o.ID) // it tells nothing (what was kept was reminders): nothing leaves
			continue
		}
		if noDigest[[2]string{o.Channel, n.Cluster}] {
			continue // its digest could not be made: the lines kept do not leave alone, nor what follows them
		}
		target := n.Cluster + "/" + n.ID
		if held[target] || down {
			continue
		}
		if n.Phase == PhaseDigest {
			fresh, err := e.refreshDigest(ctx, n, o.Channel)
			if err != nil { // what is true now is unknown: it is tried again soon, the channel did not fail
				e.log.Error("alerts: digest", "channel", o.Channel, "err", err)
				e.postpone(ctx, o.ID, o.Tries, now.Add(retryDelay(0)).UnixMilli())
				continue
			}
			n = fresh
		}
		if n.Phase == PhaseReminder {
			// A reminder says what is true when it leaves, not when it was queued: what was taken, closed or
			// silenced since is out of it, and with nothing left it does not leave.
			queued := n.Episodes()
			fresh, ok, err := e.refreshReminder(ctx, n, o.Channel, now.UnixMilli())
			if err != nil {
				// What is true now is unknown: nothing leaves on what was true when it was queued. It is tried
				// again soon, with its tries unchanged (the channel did not fail).
				e.log.Error("alerts: reminders", "channel", o.Channel, "err", err)
				e.postpone(ctx, o.ID, o.Tries, now.Add(retryDelay(0)).UnixMilli())
				continue
			}
			n = fresh
			// What the reminder no longer names keeps no failure of it: the page must not say a channel fails
			// for an alert that is no longer to be told.
			e.clearGivenUp(ctx, o.Channel, queued, n, ok)
			if !ok {
				e.sent(ctx, o.ID)
				continue
			}
		}
		if e.capped(ctx, o, n, now) {
			held[target] = true // what follows it in this round waits for it
			continue
		}
		details := map[string]any{"channel": o.Channel, "phase": n.Phase, "kind": n.Kind, "severity": n.Severity}
		err := send(ctx, n)
		if errors.As(err, new(afterAccept)) {
			// The relay took the mail and only the goodbye failed: it went, and a new try would send it twice.
			e.log.Warn("alerts: the relay took the mail, its goodbye failed", "channel", o.Channel, "alert", n.ID, "err", err)
			err = nil
		}
		if err != nil && ctx.Err() != nil {
			return // the stop ended the send: not a failure of the channel, nothing is counted, the line is tried again
		}
		if err != nil {
			held[target] = true
			down = unreachable(err)
			e.log.Warn("alerts: not sent", "channel", o.Channel, "alert", n.ID, "tries", o.Tries+1, "err", err)
			details["error"] = err.Error() // the audit trail keeps the error as it was; the page says its class
			details["reason"] = classify(err)
			details["tries"] = o.Tries + 1
			giveUp := o.Tries+1 >= maxTries || permanentFailure(err)
			// A digest that waits for a new try notes nothing on the alerts (it names some it may never tell); given up, it says so.
			if n.Phase != PhaseDigest || giveUp {
				e.recordDelivery(ctx, n, o.Channel, now.UnixMilli(), classify(err))
			}
			if !giveUp { // the line that waits keeps since when it fails and why
				if err := e.st.FailedTry(ctx, o.ID, now.UnixMilli(), classify(err)); err != nil {
					e.log.Error("alerts: delivery", "channel", o.Channel, "err", err)
				}
			}
			permanent := permanentFailure(err)
			if giveUp {
				if kind, title := n.lost(); kind != "" {
					details["lost"], details["title"] = kind, title
					if a := n.lostApproval(); a != nil {
						details["approval"] = a
					}
				}
			}
			if o.Tries == 0 || o.Tries+1 >= maxTries || permanent {
				e.audit(ctx, "alert.failed", target, details)
			}
			if o.Tries+1 >= maxTries || permanent {
				e.sent(ctx, o.ID)
				continue
			}
			e.postpone(ctx, o.ID, o.Tries+1, now.Add(retryDelay(o.Tries)).UnixMilli())
			continue
		}
		// The mail went: what records it is not cut by the stop, or the line would be sent again on the next start.
		ctx := context.WithoutCancel(ctx)
		e.countSent(ctx, o.Channel, now, n)
		// What the page of the sendings counts, whatever the phase: one message, under the name of its channel.
		if err := e.st.RecordSent(ctx, o.Channel, n.Cluster, now.UnixMilli()); err != nil {
			e.log.Error("alerts: sent count", "channel", o.Channel, "err", err)
		}
		if n.Phase == PhaseReminder {
			// No line of the trail for a reminder that went (the failures are), and no event: the count of the
			// alerts it named is its record.
			e.recordReminders(ctx, n, o.Channel, now.UnixMilli())
		} else {
			e.audit(ctx, "alert.sent", target, details)
			e.recordDelivery(ctx, n, o.Channel, now.UnixMilli(), "")
		}
		e.sent(ctx, o.ID)
	}
}

// sent, postpone and audit say in the journal what the store did not take: the outbox is read again
// on the next round, so a line that failed to be marked is only sent twice, and it must be known.
func (e *Engine) sent(ctx context.Context, id int64) {
	if err := e.st.Sent(ctx, id); err != nil && ctx.Err() == nil {
		e.log.Error("alerts: outbox", "id", id, "err", err)
	}
}

func (e *Engine) postpone(ctx context.Context, id int64, tries int, at int64) {
	if err := e.st.Postpone(ctx, id, tries, at); err != nil && ctx.Err() == nil {
		e.log.Error("alerts: postpone", "id", id, "err", err)
	}
}

func (e *Engine) audit(ctx context.Context, action, target string, details map[string]any) {
	if err := e.st.Audit(ctx, system, action, target, details); err != nil && ctx.Err() == nil {
		e.log.Error("alerts: audit", "action", action, "err", err)
	}
}

// droppedShown is how many of the messages lost with a channel the journal names.
const droppedShown = 20

// droppedObjects is how many objects of a message lost the journal names.
const droppedObjects = 3

// dropRemoved gives up what waits for a channel that left the configuration, and says it in the journal.
func (e *Engine) dropRemoved(ctx context.Context) {
	channels, err := e.st.ChannelsWaiting(ctx)
	if err != nil {
		e.log.Error("alerts: outbox", "err", err)
		return
	}
	for _, ch := range channels {
		if e.sender(ch) == nil {
			e.dropChannel(ctx, ch)
		}
	}
}

// dropChannel writes one line of the journal by cluster and removes the lines, both in one transaction: a stop or a
// failure leaves the lines to be said again and writes nothing twice. A cluster whose lines have nothing to say (an empty
// digest) has no line.
func (e *Engine) dropChannel(ctx context.Context, channel string) {
	lines, err := e.st.ChannelLines(ctx, channel)
	if err != nil || len(lines) == 0 {
		if err != nil {
			e.log.Error("alerts: outbox", "channel", channel, "err", err)
		}
		return
	}
	var clusters []string
	lost := map[string][]map[string]any{}
	waiting := map[string]int{} // the lines of the queue by cluster: n counts notifications, messages names the alerts they carry
	for _, o := range lines {
		var n Notification
		if json.Unmarshal(o.Payload, &n) != nil {
			continue // unreadable: it could never have been sent
		}
		msgs := n.droppedMessages()
		if len(msgs) == 0 {
			continue
		}
		if _, ok := lost[n.Cluster]; !ok {
			clusters = append(clusters, n.Cluster)
		}
		lost[n.Cluster] = append(lost[n.Cluster], msgs...)
		waiting[n.Cluster]++
	}
	var said []store.DroppedLine
	for _, c := range clusters {
		all := lost[c]
		details := map[string]any{"channel": channel, "n": waiting[c]}
		if len(all) > droppedShown {
			details["more"], all = len(all)-droppedShown, all[:droppedShown]
		}
		details["messages"] = all
		said = append(said, store.DroppedLine{Target: c + "/" + channel, Details: details})
	}
	if err := e.st.DropLinesSaying(ctx, system, "alert.dropped", channel, lines[len(lines)-1].ID, said); err != nil && ctx.Err() == nil {
		e.log.Error("alerts: outbox", "channel", channel, "err", err)
	}
}

// droppedMessages is what the journal keeps of a message lost with its channel: its phase, its kind, its subject and
// its first objects, never its body or an address. A digest and a reminder give the alerts they carry.
func (n Notification) droppedMessages() []map[string]any {
	one := func(phase, kind, subject string, items []string) map[string]any {
		m := map[string]any{"phase": phase, "kind": kind}
		if subject != "" {
			m["subject"] = subject
		}
		if len(items) > 0 {
			m["items"] = items[:min(len(items), droppedObjects)] // the first objects, and how many there are
			if len(items) > droppedObjects {
				m["total"] = len(items)
			}
		}
		return m
	}
	var out []map[string]any
	switch {
	case n.Phase == PhaseDigest && n.Digest != nil && (len(n.Digest.List) > 0 || len(n.Digest.Events) > 0):
		for _, a := range n.Digest.List {
			out = append(out, one(n.Phase, a.Kind, a.Subject, a.Items))
		}
		for _, ev := range n.Digest.Events {
			out = append(out, one(PhaseEvent, ev.Rule, "", nil))
		}
	case n.Phase == PhaseReminder && len(n.Alerts) > 0:
		for _, a := range n.Alerts {
			out = append(out, one(n.Phase, a.Kind, a.Subject, a.Items))
		}
	case n.Phase == PhaseApproval && n.Approval != nil:
		out = append(out, one(n.Phase, cmp.Or(n.Approval.Gesture, n.Approval.Kind), n.Approval.Target, nil))
	case n.Phase == PhaseEvent:
		kind := n.Rule
		if len(n.EventTypes) > 0 {
			kind = n.EventTypes[0]
		}
		out = append(out, one(n.Phase, kind, "", n.Items)) // the subject of an event is the name of its rule
	case n.Phase == PhaseDigest || n.Phase == PhaseReminder:
		// nothing to say
	default:
		out = append(out, one(n.Phase, n.Kind, n.Subject, n.Items))
	}
	return out
}
