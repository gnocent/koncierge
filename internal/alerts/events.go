package alerts

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/store"
)

// KindEvent is the kind of the notifications of an event rule (alerts.events): not a problem of
// the diagnosis, so no alert follows it.
const KindEvent = "event"

// eventItems is how many objects a notification of events names.
const eventItems = 3

// Event origins, as the journal writes them in the details of an event (`by`).
const (
	byKoncierge = "koncierge"
	byOutside   = "outside"
)

// SetLanguage sets the language of the lines of the notifications of events, en or fr; the
// language of the assistant (assistant.language), as the diagnosis of an alert is written in.
func (e *Engine) SetLanguage(lang string) { e.lang = lang }

// NotifyEvents queues ONE notification for a batch of events of one rule on one cluster: what the
// rule watched in the journal and found, grouped by whoever called (the tracker of the journal).
// It is sent once, as is: no alert is followed (no start, no end, nothing waits for min_duration),
// and alerts.exclude, which is about kinds of problems, does not apply. It goes to the global
// channels and to the teams that own a topic or a group of the events, as an alert does, and is
// written to the journal of the notifications and to the outbox in one transaction, with the record
// of each event of the batch as notified (store.NotifyEvents).
//
// An event whose object was under a silence (of the cluster, or of the object itself) on the date of
// the event, or that an operation declared on the cluster expected (expected.go), is left out of the batch, for good: it is not sent later. It says whether anything was queued.
func (e *Engine) NotifyEvents(ctx context.Context, cluster string, rule config.EventRule, events []store.Event) (bool, error) {
	if len(events) == 0 {
		return false, nil
	}
	now := e.clk.Now().UnixMilli()
	// A silence is judged at the date of the event, not at the time of the sending: the silences that were
	// running at the oldest event are read, and each event keeps those that covered its own date.
	oldest := now
	for _, ev := range events {
		oldest = min(oldest, ev.TsHi)
	}
	silences, err := e.st.Silences(ctx, cluster, oldest)
	if err != nil {
		return false, err
	}
	kept := slices.DeleteFunc(slices.Clone(events), func(ev store.Event) bool { return eventSilenced(silences, ev, now) || e.expectsEvent(cluster, ev) })
	if len(kept) == 0 {
		return false, nil
	}
	n := e.eventNotification(cluster, rule, kept, now)
	// The teams are those of every object of the batch, not only of the few it names.
	channels, payload, err := e.outbox(n, e.eventTeams(kept))
	if err != nil {
		return false, err
	}
	// Each event of the batch is recorded as notified by the rule with the notification itself.
	if err := e.st.NotifyEvents(ctx, cluster, channels, payload, now, rule.Name, kept); err != nil {
		return false, err
	}
	return true, nil
}

// eventNotification is the notification of a batch of events, which is not empty.
func (e *Engine) eventNotification(cluster string, rule config.EventRule, events []store.Event, now int64) Notification {
	n := Notification{Cluster: cluster, ID: KindEvent + ":" + rule.Name, Kind: KindEvent, Severity: rule.Level(), Subject: rule.Name,
		Phase: PhaseEvent, Since: events[0].TsHi, At: now, Total: len(events), Rule: rule.Name, Last: events[0].TsHi, Lang: e.lang}
	subjects := map[string]bool{}
	for i, ev := range events {
		subjects[ev.Subject] = true
		n.Since, n.Last = min(n.Since, ev.TsHi), max(n.Last, ev.TsHi)
		if !slices.Contains(n.EventTypes, ev.Type) {
			n.EventTypes = append(n.EventTypes, ev.Type)
		}
		if len(n.Items) < eventItems && !slices.Contains(n.Items, ev.Subject) {
			n.Items = append(n.Items, ev.Subject)
		}
		// The origin is told when the events agree on it.
		if by := eventBy(ev); i == 0 {
			n.By = by
		} else if by != n.By {
			n.By = ""
		}
	}
	n.Objects = len(subjects)
	return n
}

// eventObject says what an event is about, a topic or a group, and its name; the kind is empty for
// the others (a broker, the cluster, an ACL).
func eventObject(typ, subject string) (kind, name string) {
	switch {
	case strings.HasPrefix(typ, "topic_"), strings.HasPrefix(typ, "partition"), strings.HasPrefix(typ, "leader_"),
		strings.HasPrefix(typ, "isr_"), strings.HasPrefix(typ, "replicas_"), strings.HasPrefix(typ, "reassignment_"):
		topic, _, _ := strings.Cut(subject, "/") // a partition is topic/number
		return "topic", topic
	case strings.HasPrefix(typ, "group_"), typ == store.EvOffsetsRewound, typ == store.EvOffsetsRemoved, typ == store.EvOffsetBeyondEnd:
		return "group", subject
	}
	return "", subject
}

// eventTeams names the teams that own a topic or a group among the objects of the events.
func (e *Engine) eventTeams(events []store.Event) []string {
	ts := e.teamsNow()
	if len(ts.channels) == 0 {
		return nil
	}
	owned := map[string]bool{}
	for _, ev := range events {
		switch kind, name := eventObject(ev.Type, ev.Subject); kind {
		case "topic":
			owned[ts.teams.Topic(name)] = true
		case "group":
			owned[ts.teams.Group(name)] = true
		}
	}
	var out []string
	for _, name := range ts.teams.Names() {
		if owned[name] {
			out = append(out, name)
		}
	}
	return out
}

// eventSlack is how far after the date of an event a silence may have been made and still cover it: the journal
// dates an event by its capture, which is up to a capture before the moment the event was seen.
const eventSlack = int64(time.Minute / time.Millisecond)

// eventSilenced says whether a silence covered an event when it happened (from its creation to its end): all
// of its cluster, or its object. An event dated after now (a clock that moved) is taken at now.
func eventSilenced(silences []store.Silence, ev store.Event, now int64) bool {
	_, name := eventObject(ev.Type, ev.Subject)
	at := min(ev.TsHi, now)
	for _, s := range silences {
		if s.Created <= at+eventSlack && at < s.Until && (s.Object == "" || s.Object == name || s.Object == ev.Subject) {
			return true
		}
	}
	return false
}

// eventBy reads the origin that the journal gives an event: by Koncierge, or outside it. Anything
// else, or nothing, is unknown.
func eventBy(ev store.Event) string {
	var d struct {
		By any `json:"by"`
	}
	if json.Unmarshal(ev.Details, &d) != nil {
		return ""
	}
	if by, ok := d.By.(string); ok && (by == byKoncierge || by == byOutside) {
		return by
	}
	return ""
}

// phrase says an event type for one object (one, with the object in %s) and for several (many,
// after their number).
type phrase struct{ one, many string }

var eventPhrases = map[string]map[string]phrase{
	"en": {
		"broker_joined":           {"Broker %s joined", "brokers joined"},
		"broker_left":             {"Broker %s left", "brokers left"},
		"broker_restarted":        {"Broker %s restarted", "brokers restarted"},
		"broker_log_dirs_changed": {"Log directories of broker %s changed", "changes of the log directories of a broker"},
		"broker_config_changed":   {"Configuration of broker %s changed", "changes of the configuration of a broker"},
		"topic_created":           {"Topic %s created", "topics created"},
		"topic_deleted":           {"Topic %s deleted", "topics deleted"},
		"topic_config_changed":    {"Configuration of topic %s changed", "changes of the configuration of a topic"},
		"partitions_added":        {"Partitions added to topic %s", "additions of partitions"},
		"group_created":           {"Group %s created", "groups created"},
		"group_deleted":           {"Group %s deleted", "groups deleted"},
		"acl_added":               {"ACL added: %s", "ACLs added"},
		"acl_removed":             {"ACL removed: %s", "ACLs removed"},
		"broker_release_changed":  {"Version of broker %s changed", "changes of the version of a broker"},
	},
	"fr": {
		"broker_joined":           {"Broker %s arrivé", "brokers arrivés"},
		"broker_left":             {"Broker %s parti", "brokers partis"},
		"broker_restarted":        {"Broker %s redémarré", "brokers redémarrés"},
		"broker_log_dirs_changed": {"Répertoires de journaux du broker %s modifiés", "modifications des répertoires de journaux d'un broker"},
		"broker_config_changed":   {"Configuration du broker %s modifiée", "configurations de broker modifiées"},
		"topic_created":           {"Topic %s créé", "topics créés"},
		"topic_deleted":           {"Topic %s supprimé", "topics supprimés"},
		"topic_config_changed":    {"Configuration du topic %s modifiée", "configurations de topic modifiées"},
		"partitions_added":        {"Partitions ajoutées au topic %s", "ajouts de partitions"},
		"group_created":           {"Groupe %s créé", "groupes créés"},
		"group_deleted":           {"Groupe %s supprimé", "groupes supprimés"},
		"acl_added":               {"ACL ajoutée : %s", "ACL ajoutées"},
		"acl_removed":             {"ACL retirée : %s", "ACL retirées"},
		"broker_release_changed":  {"Version du broker %s modifiée", "modifications de la version d'un broker"},
	},
}

// eventLine is the line of a notification of events, readable without the interface: where, what,
// when, and the first objects. The times are UTC, and say so.
func (n Notification) eventLine() string {
	fr := n.Lang == "fr"
	lang := "en"
	if fr {
		lang = "fr"
	}
	at := func(ms int64) string { return time.UnixMilli(ms).UTC().Format("15:04") }
	list := strings.Join(n.Items, ", ")
	var p phrase
	var known bool
	if len(n.EventTypes) == 1 {
		p, known = eventPhrases[lang][n.EventTypes[0]]
	}
	var what string
	switch {
	case n.Total > 1 && known:
		what = fmt.Sprintf("%d %s", n.Total, p.many)
	case n.Total > 1 && fr:
		what = fmt.Sprintf("%d événements (%s)", n.Total, strings.Join(n.EventTypes, ", "))
	case n.Total > 1:
		what = fmt.Sprintf("%d events (%s)", n.Total, strings.Join(n.EventTypes, ", "))
	case known:
		what = fmt.Sprintf(p.one, list)
	case fr:
		what = fmt.Sprintf("Événement %s : %s", strings.Join(n.EventTypes, ", "), list)
	default:
		what = fmt.Sprintf("Event %s: %s", strings.Join(n.EventTypes, ", "), list)
	}
	// One date for one event, or for events of the same minute; else the two dates around them.
	from, to := at(n.Since), at(n.Last)
	var when string
	switch {
	case from == to && fr:
		when = " à " + from + " UTC"
	case from == to:
		when = " at " + from + " UTC"
	case fr:
		when = fmt.Sprintf(" entre %s et %s UTC", from, to)
	default:
		when = fmt.Sprintf(" between %s and %s UTC", from, to)
	}
	line := fmt.Sprintf("[%s] %s%s", n.Cluster, what, when)
	if n.Total > 1 && len(n.Items) > 0 {
		// The French colon keeps a space before it.
		colon := ": "
		if fr {
			colon = " : "
		}
		line += colon + list
		if more := n.more(); more > 0 && fr {
			line += fmt.Sprintf(" et %d autre%s", more, plural(more))
		} else if more > 0 {
			line += fmt.Sprintf(" and %d other%s", more, plural(more))
		}
	}
	return line + eventOrigin(n.By, fr)
}

func plural(n int) string {
	if n > 1 {
		return "s"
	}
	return ""
}

// eventOrigin says, at the end of a line, who made the event when the journal knows.
func eventOrigin(by string, fr bool) string {
	switch {
	case by == byOutside && fr:
		return ", hors de Koncierge"
	case by == byOutside:
		return ", outside Koncierge"
	case by == byKoncierge && fr:
		return ", par Koncierge"
	case by == byKoncierge:
		return ", by Koncierge"
	}
	return ""
}
