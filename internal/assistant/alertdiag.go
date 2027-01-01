package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// The diagnosis of an alert that was just confirmed: the figures of the problem
// and its probable cause, from the diagnostic tools of the catalogue when the
// problem is about a consumer group or a topic, from the problem itself and the
// API otherwise. No model: it is the same text each time for the same figures.
// The engine of the alerts plugs it in (alerts.Diagnoser) without knowing of
// the assistant.

// systemUser is who Koncierge reads as when nobody asked: an alert, at the hour
// it opens. It reads, as any reader does.
var systemUser = auth.User{Name: "koncierge", Role: auth.RoleReader}

// AlertDiagnoser words the diagnosis of the alerts.
type AlertDiagnoser struct {
	cat  *Catalogue
	now  func() time.Time
	lang string
}

// AlertDiagnoser gives the diagnoser of the alerts, which reads through the
// catalogue and dates its readings with now. It speaks English.
func (c *Catalogue) AlertDiagnoser(now func() time.Time) *AlertDiagnoser {
	return &AlertDiagnoser{cat: c, now: now}
}

// In makes the diagnoser speak a language, en (the default) or fr: the one of
// the comment of the assistant, assistant.language.
func (a *AlertDiagnoser) In(lang string) *AlertDiagnoser {
	a.lang = lang
	return a
}

// maxDiagnosisFacts bounds the figures of a diagnosis.
const maxDiagnosisFacts = 8

// diagnosing is a diagnosis in the making. It is worded in English, or in French
// when fr: each text is given in both languages where it is built (say), and the
// labels, which are shared, are translated when they are written (french.go).
type diagnosing struct {
	cluster string
	fr      bool
	facts   []store.Fact
	links   []store.Link
	now     time.Time
	// plain is the clear text of a threshold that is crossed (rules_plain.go).
	plain *store.Plain
}

// say gives the text in the language of the diagnosis.
func (d *diagnosing) say(en, fr string) string {
	if d.fr {
		return fr
	}
	return en
}

// workerReason says what was observed of a worker that seems unusable (the first part of the detail of its problem).
func (d *diagnosing) workerReason(reason string) string {
	switch reason {
	case "all_failed":
		return d.say("all its tasks failed while tasks of the same connectors run elsewhere", "toutes ses tâches sont en échec alors que des tâches des mêmes connecteurs tournent ailleurs")
	case "unhealthy":
		return d.say("/health answers an error, or is still starting after 10 minutes", "/health répond une erreur, ou démarre encore au bout de 10 minutes")
	case "config_behind":
		return d.say("its assignment carries an error", "son affectation porte une erreur")
	}
	return reason
}

// num writes a count: plain digits, or as the French interface does.
func (d *diagnosing) num(n int64) string {
	if d.fr {
		return frInt(n)
	}
	return strconv.FormatInt(n, 10)
}

// label gives the label of a figure or of a link in the language of the
// diagnosis; the labels are written in English.
func (d *diagnosing) label(l string) string {
	if w, ok := frLabels[l]; ok && d.fr {
		return w
	}
	return l
}

func (d *diagnosing) fact(label, value, link string) {
	if len(d.facts) < maxDiagnosisFacts && value != "" {
		d.facts = append(d.facts, store.Fact{Label: d.label(label), Value: value, Link: link})
	}
}

// first gives the figures of the first four objects of a problem, then how many objects they leave out: those past the
// fourth, and those that have no figure.
func (d *diagnosing) first(iss diag.Issue, figure func(it diag.Item)) {
	before := len(d.facts)
	for _, it := range iss.Items[:min(4, len(iss.Items))] {
		figure(it)
	}
	if named := len(d.facts) - before; named > 0 {
		d.others(iss.Total - named)
	}
}

func (d *diagnosing) others(n int) {
	if n > 0 {
		d.fact(d.say("Others", "Autres"), d.num(int64(n)), "")
	}
}

func (d *diagnosing) link(label, path string) {
	d.links = append(d.links, store.Link{Label: d.label(label), Path: path})
}

// Diagnose gives the diagnosis of a problem of a cluster. It fails only when ctx
// ends; a tool that cannot answer (the object left) leaves the figures of the
// problem alone.
func (a *AlertDiagnoser) Diagnose(ctx context.Context, cluster string, iss diag.Issue) (store.Diagnosis, error) {
	env := Env{User: systemUser, Loc: time.UTC, Now: a.now(), Lang: a.lang}
	d := &diagnosing{cluster: cluster, fr: a.lang == "fr", now: env.Now}
	d.link("Problem", "/c/"+esc(cluster)+"?"+url.Values{"focus": {iss.ID}}.Encode())
	summary := headline(iss)
	if d.fr {
		summary = headlineFR(iss)
	}
	var cause string
	switch iss.Kind {
	case diag.KindStoppedWithLag, diag.KindGrowingLag, diag.KindGroupLate, diag.KindRetentionRisk, diag.KindRebalancing, diag.KindGroupStuck:
		cause = a.group(ctx, env, d, iss)
	case diag.KindGroupNoPosition:
		summary += " " + noPositionAction(iss, d.fr)
		d.noPositionFacts(iss, env.Now)
	case diag.KindOffline, diag.KindUnderMinISR, diag.KindReassignment, diag.KindExposedBroker, diag.KindExposedMachine, diag.KindExposedRack:
		cause = a.topic(ctx, env, d, iss)
	case diag.KindRackLost, diag.KindMachineLost, diag.KindBrokerLost, diag.KindBrokerFenced:
		summary = a.lost(ctx, env, d, iss, summary)
	case diag.KindCertExpiring:
		summary += " " + certAction(iss, d.fr)
		d.certFacts(iss)
	default:
		d.issueFacts(iss)
	}
	if err := ctx.Err(); err != nil {
		return store.Diagnosis{}, err
	}
	if cause != "" {
		// The tool spoke of the worst object: with several, say which.
		if iss.Total > 1 && len(iss.Items) > 0 {
			cause = d.say("Worst, "+iss.Items[0].Name+": "+cause, "Le pire, "+iss.Items[0].Name+" : "+lowerFirst(cause))
		}
		summary += " " + cause
	}
	return store.Diagnosis{Summary: summary, Facts: d.facts, Links: d.links, Plain: d.plain}, nil
}

// which names the objects of a problem: the one, or how many.
func which(iss diag.Issue, one, many string) string {
	if iss.Total == 1 && len(iss.Items) == 1 {
		return one + " " + iss.Items[0].Name
	}
	return fmt.Sprintf("%d %s", iss.Total, many)
}

// allStopped says that every group of a stopped_with_lag problem is stopped, which is what its
// sentence says; one caught by the retention, or not told, is worded by its verdict (verdictCounts).
func allStopped(iss diag.Issue) bool {
	for v, n := range iss.ByVerdict {
		if n > 0 && v != diag.VerdictStopped {
			return false
		}
	}
	return true
}

// verdictCounts words how many groups of a stopped_with_lag problem have each verdict:
// "1 stopped, 1 threatened by retention, 1 undetermined".
func verdictCounts(iss diag.Issue, fr bool) string {
	var parts []string
	for _, v := range []string{diag.VerdictStopped, diag.VerdictRetention, diag.VerdictUnknown} {
		n := iss.ByVerdict[v]
		if n == 0 {
			continue
		}
		var word string
		switch {
		case !fr:
			word = map[string]string{diag.VerdictStopped: "stopped", diag.VerdictRetention: "threatened by retention", diag.VerdictUnknown: "undetermined"}[v]
		case v == diag.VerdictStopped:
			word = frPlural(int64(n), "arrêté", "arrêtés")
		case v == diag.VerdictRetention:
			word = frPlural(int64(n), "menacé par la rétention", "menacés par la rétention")
		default:
			word = frPlural(int64(n), "indéterminé", "indéterminés")
		}
		parts = append(parts, fmt.Sprintf("%d %s", n, word))
	}
	return strings.Join(parts, ", ")
}

// overrun says whether the retention is known to have deleted unread messages of each group: while one has none known, it
// threatens them.
func overrun(iss diag.Issue) bool {
	return len(iss.Items) == iss.Total && !slices.ContainsFunc(iss.Items, func(it diag.Item) bool { return it.Overrun == 0 })
}

// headline is the first words of a diagnosis: the problem in a sentence. Counts
// come after a colon, so that no sentence has to agree with them.
func headline(iss diag.Issue) string {
	c := iss.Counts
	one := iss.Total == 1 && len(iss.Items) == 1
	// is says "is" of one object, "are" of several.
	is := plural(iss.Total, "is", "are")
	switch iss.Kind {
	case diag.KindRackLost:
		return fmt.Sprintf("Rack %s is lost; partitions affected: %d.", iss.Subject, c.Partitions)
	case diag.KindMachineLost:
		return fmt.Sprintf("Host %s is lost; partitions affected: %d.", iss.Subject, c.Partitions)
	case diag.KindBrokerLost:
		return fmt.Sprintf("Broker %s is lost; partitions affected: %d.", iss.Subject, c.Partitions)
	case diag.KindBrokerFenced:
		return fmt.Sprintf("Broker %s is isolated: it runs and still answers, but the controller has set it aside; partitions affected: %d.", iss.Subject, c.Partitions)
	case diag.KindBrokerMute:
		return fmt.Sprintf("Broker %s says nothing: it is set aside from the collection, its values are from before.", iss.Subject)
	case diag.KindLogDirOffline:
		return fmt.Sprintf("Broker %s reports %s offline: the broker runs, its replicas on %s are offline.", iss.Subject, plural(iss.Total, "a log directory", fmt.Sprintf("%d log directories", iss.Total)), plural(iss.Total, "it", "them"))
	case diag.KindOffline:
		return fmt.Sprintf("Partitions without a leader: %d (%s).", c.Offline, which(iss, "topic", "topics"))
	case diag.KindUnderMinISR:
		return fmt.Sprintf("Partitions below min.insync.replicas: %d (%s).", c.UnderMinISR, which(iss, "topic", "topics"))
	case diag.KindOutOfISR:
		return fmt.Sprintf("Partitions with a replica out of sync: %d (%s).", c.UnderReplicated, which(iss, "topic", "topics"))
	case diag.KindReassignment:
		return fmt.Sprintf("A reassignment is running; partitions moving: %d (%s).", c.Partitions, which(iss, "topic", "topics"))
	case diag.KindExposedBroker:
		return fmt.Sprintf("%s would be stopped by the loss of one broker.", which(iss, "Topic", "topics"))
	case diag.KindExposedMachine:
		return fmt.Sprintf("%s would be stopped by the loss of one host.", which(iss, "Topic", "topics"))
	case diag.KindExposedRack:
		return fmt.Sprintf("%s would be stopped by the loss of one rack.", which(iss, "Topic", "topics"))
	case diag.KindStoppedWithLag:
		if !allStopped(iss) {
			return fmt.Sprintf("%s %s behind with no reader (%s); messages waiting: %d.", which(iss, "Group", "groups"), is, verdictCounts(iss, false), c.Lag)
		}
		return fmt.Sprintf("%s stopped with %d messages waiting.", which(iss, "Group", "groups"), c.Lag)
	case diag.KindGrowingLag:
		return fmt.Sprintf("%s lagging more and more: %d messages behind.", which(iss, "Group", "groups"), c.Lag)
	case diag.KindGroupLate:
		return fmt.Sprintf("%s %s late: the oldest unread message is more than 5 minutes old; messages waiting: %d.", which(iss, "Group", "groups"), is, c.Lag)
	case diag.KindGroupStuck:
		return fmt.Sprintf("%s stuck: its members are present but no position moves; messages waiting: %d.", which(iss, "Group", "groups"), c.Lag)
	case diag.KindRetentionRisk:
		if !overrun(iss) {
			return fmt.Sprintf("%s %s threatened by the retention: unread messages are close to being deleted, or already are.", which(iss, "Group", "groups"), is)
		}
		return fmt.Sprintf("%s %s caught up by the retention: unread messages are being deleted.", which(iss, "Group", "groups"), is)
	case diag.KindRebalancing:
		return fmt.Sprintf("%s %s rebalancing too often or for too long.", which(iss, "Group", "groups"), is)
	case diag.KindMemberLagging:
		return fmt.Sprintf("%s %s a member behind the epoch of the group, or still holding what is no longer in its target assignment.", which(iss, "Group", "groups"), plural(iss.Total, "has", "have"))
	case diag.KindNoReader:
		return fmt.Sprintf("%s %s data that no consumer group reads.", which(iss, "Topic", "topics"), plural(iss.Total, "holds", "hold"))
	case diag.KindDiskFull:
		if one {
			return fmt.Sprintf("The disk of broker %s is almost full.", iss.Items[0].Name)
		}
		return fmt.Sprintf("%d disks are almost full.", iss.Total)
	case diag.KindDiskImbalance:
		return "The disks of the brokers are used very unevenly."
	case diag.KindDiskSaturation:
		if one {
			return fmt.Sprintf("The disk of broker %s will be full in %s at this rate.", iss.Items[0].Name, inHours(iss.Items[0].Value))
		}
		return fmt.Sprintf("%d disks will be full at this rate, the first in %s.", iss.Total, inHours(iss.Items[0].Value))
	case diag.KindProducerSilent:
		if one {
			return fmt.Sprintf("Topic %s has been silent for %s (usually %s msg/min).", iss.Items[0].Name, silentFor(iss.Items[0].Value, false), silentRate(iss.Items[0], false))
		}
		return fmt.Sprintf("%d topics usually written to have gone silent.", iss.Total)
	case diag.KindRuleCrossed:
		return ruleHeadline(iss)
	case diag.KindCertExpiring:
		return certHeadline(iss, false)
	case diag.KindCollectionFailed:
		return "Koncierge cannot read the cluster."
	case diag.KindCollectionPartial:
		return "Part of the cluster could not be read."
	case diag.KindClusterChanged:
		return "The address of the cluster answers for another cluster than the one the history keeps: nothing is recorded or changed."
	case diag.KindReadingIncomplete:
		return readingHeadline(iss, false)
	case diag.KindGroupNoPosition:
		return noPositionHeadline(iss, false)
	case diag.KindStorageFailed:
		return "Koncierge cannot write its history."
	case diag.KindMovePaused:
		return "A reassignment is paused."
	case diag.KindReplayPaused:
		return "A replay of messages is paused."
	case diag.KindConnectorFailed:
		if c.FailedTasks > 0 {
			return fmt.Sprintf("Connector %s failed; tasks failed: %d.", iss.Subject, c.FailedTasks)
		}
		return fmt.Sprintf("Connector %s failed.", iss.Subject)
	case diag.KindConnectUnreachable:
		return fmt.Sprintf("Kafka Connect %s does not answer: its connectors are shown as they were last read.", iss.Subject)
	case diag.KindConnectorDLQ:
		return fmt.Sprintf("Connector %s put messages in its dead letter queue in the last 15 minutes; it goes on and nothing shows as failed.", iss.Subject)
	case diag.KindConnectWorkerUnusable:
		return fmt.Sprintf("Connect worker %s seems to serve nothing (observed, not a cause).", iss.Subject)
	case diag.KindConnectTasksUnassigned:
		return fmt.Sprintf("Kafka Connect %s has tasks without a worker for longer than the delay of rebalancing.", iss.Subject)
	case diag.KindMetadataLogUnreadable:
		if iss.Subject != "" {
			return fmt.Sprintf("The log of the metadata cannot be read: the controller refuses the account (right %s missing); the events keep the dates of the captures.", iss.Subject)
		}
		return "The log of the metadata cannot be read: the controller does not answer or fails; the events keep the dates of the captures."
	case diag.KindQuorumUnreadable:
		if iss.Subject != "" {
			return fmt.Sprintf("The quorum of the metadata is not read: the cluster refuses the account (right %s missing), so the controllers are not watched.", iss.Subject)
		}
		return "The quorum of the metadata is not read: the controllers are not watched."
	case diag.KindControllerLost:
		return controllerHeadline(iss)
	case diag.KindAgentSilent:
		if one {
			return fmt.Sprintf("The metrics agent of broker %s does not answer.", iss.Items[0].Name)
		}
		return fmt.Sprintf("The metrics agents of %d brokers do not answer.", iss.Total)
	case diag.KindHostAgentSilent:
		if one {
			return fmt.Sprintf("The node_exporter of host %s does not answer.", iss.Items[0].Name)
		}
		return fmt.Sprintf("The node_exporter of %d hosts do not answer.", iss.Total)
	case diag.KindThreadsSaturated:
		if one {
			return fmt.Sprintf("The request handler threads of broker %s are saturated: %d%% idle.", iss.Items[0].Name, iss.Items[0].Value)
		}
		return fmt.Sprintf("The request handler threads of %d brokers are saturated.", iss.Total)
	case diag.KindNetworkThreadsSaturated:
		if one {
			return fmt.Sprintf("The network threads of broker %s are saturated: %d%% idle.", iss.Items[0].Name, iss.Items[0].Value)
		}
		return fmt.Sprintf("The network threads of %d brokers are saturated.", iss.Total)
	case diag.KindHostDiskFull:
		if one {
			return fmt.Sprintf("The file system %s is almost full: %d%% used.", iss.Items[0].Name, iss.Items[0].Value)
		}
		return fmt.Sprintf("%d file systems of hosts are almost full.", iss.Total)
	case diag.KindHostDiskSaturation:
		if one {
			return fmt.Sprintf("The file system %s will be full in %s at this rate.", iss.Items[0].Name, inHours(iss.Items[0].Value))
		}
		return fmt.Sprintf("%d file systems of hosts will be full at this rate, the first in %s.", iss.Total, inHours(iss.Items[0].Value))
	}
	if s := moreHeadline(iss, false); s != "" {
		return s
	}
	return strings.ReplaceAll(iss.Kind, "_", " ") + "."
}

// controllerHeadline words controller_lost in English: which controllers are silent, and what the
// voters that answer still allow.
func controllerHeadline(iss diag.Issue) string {
	if q := iss.Quorum; q != nil && q.Unread {
		s := fmt.Sprintf("The controller quorum no longer answers (%d voter%s known): no more change of metadata (no topic created, no leader elected).", q.Voters, plural(q.Voters, "", "s"))
		if len(iss.Items) > 0 {
			s += " Silent already before: " + itemNames(iss.Items) + "."
		}
		return s
	}
	who := fmt.Sprintf("%d controllers are silent", iss.Total)
	if iss.Total == 1 && len(iss.Items) == 1 {
		who = "Controller " + iss.Items[0].Name + " is silent"
	}
	if q := iss.Quorum; q != nil {
		if iss.Severity == diag.Severe {
			return fmt.Sprintf("%s: %d voter%s out of %d answer%s, the quorum is lost, no more change of metadata (no topic created, no leader elected).", who, q.Responding, plural(q.Responding, "", "s"), q.Voters, plural(q.Responding, "s", ""))
		}
		return fmt.Sprintf("%s: the quorum holds with %d voters out of %d.", who, q.Responding, q.Voters)
	}
	return who + "."
}

// itemNames lists the names of the objects of a problem, comma-separated.
func itemNames(items []diag.Item) string {
	names := make([]string, len(items))
	for i, it := range items {
		names[i] = it.Name
	}
	return strings.Join(names, ", ")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// objectNames lists the first objects of a problem with their figure, such as
// "orders (12), payments (3)".
func (d *diagnosing) objectNames(iss diag.Issue, n int, withValue bool) string {
	var parts []string
	for i, it := range iss.Items {
		if i == n {
			break
		}
		if withValue && it.Value > 0 {
			parts = append(parts, fmt.Sprintf("%s (%s)", it.Name, d.num(it.Value)))
		} else {
			parts = append(parts, it.Name)
		}
	}
	return d.andMore(parts, iss.Total)
}

// brokerNames is the first five brokers of a list, and how many it leaves out.
func (d *diagnosing) brokerNames(ids []int32) string {
	var parts []string
	for _, id := range ids[:min(5, len(ids))] {
		parts = append(parts, strconv.Itoa(int(id)))
	}
	return d.andMore(parts, len(ids))
}

func (d *diagnosing) andMore(parts []string, total int) string {
	s := strings.Join(parts, ", ")
	if more := total - len(parts); more > 0 {
		s += d.say(fmt.Sprintf(" and %d more", more), fmt.Sprintf(" et %s %s", frInt(more), frPlural(more, "autre", "autres")))
	}
	return s
}

// run calls a tool of the catalogue and decodes what it answers; false when it
// could not (the object left, the API refused): the diagnosis goes without.
func (a *AlertDiagnoser) run(ctx context.Context, env Env, tool string, args map[string]any, into any) bool {
	raw, _ := json.Marshal(args)
	out, err := a.cat.Run(ctx, env, tool, raw)
	return err == nil && json.Unmarshal(out, into) == nil
}

// causeText says the first cause a tool found, when it found one.
type causeText struct {
	Cause    string `json:"cause"`
	Evidence string `json:"evidence"`
	Remedy   string `json:"remedy"`
}

// firstCause is the cause that is not "nothing is abnormal".
func firstCause(causes []causeText) (causeText, bool) {
	if len(causes) == 0 || causes[0].Cause == "nothing_abnormal" {
		return causeText{}, false
	}
	return causes[0], true
}

// group diagnoses the group of a problem about groups that is the most behind
// (the problem lists them worst first). It gives the probable cause.
func (a *AlertDiagnoser) group(ctx context.Context, env Env, d *diagnosing, iss diag.Issue) string {
	if len(iss.Items) == 0 {
		d.issueFacts(iss)
		return ""
	}
	worst := iss.Items[0].Name
	var g struct {
		State   string `json:"state"`
		Members int    `json:"members"`
		coordination
		Lag        int64  `json:"lag"`
		Link       string `json:"link"`
		Without    int    `json:"partitions_without_member"`
		Rebalances int    `json:"rebalances_6h"`
		Trend      struct {
			Direction string `json:"direction"`
			Since     string `json:"growing_since"`
		} `json:"lag_trend_6h"`
		Topics []struct {
			Topic string  `json:"topic"`
			Lag   int64   `json:"lag"`
			Delay float64 `json:"delay_s"`
			Link  string  `json:"link"`
		} `json:"topics_most_behind"`
		Causes []causeText `json:"causes"`
	}
	if !a.run(ctx, env, "diagnose_group", map[string]any{"cluster": d.cluster, "group": worst}, &g) {
		d.issueFacts(iss)
		return ""
	}
	if iss.Total > 1 {
		names := d.objectNames(iss, 3, false)
		d.fact("Groups", d.say(fmt.Sprintf("%d, the most behind first: %s", iss.Total, names),
			fmt.Sprintf("%s, les plus en retard d’abord : %s", frInt(iss.Total), names)), "")
	}
	d.fact("Group", worst, g.Link)
	d.fact("State", d.say(fmt.Sprintf("%s, %d %s", g.State, g.Members, plural(g.Members, "member", "members")),
		fmt.Sprintf("%s, %s %s", frState(g.State), frInt(g.Members), frPlural(g.Members, "membre", "membres"))), "")
	if g.manual() {
		d.fact("Coordination", d.say(fmt.Sprintf("assigned by the application itself, %s", g.Active),
			fmt.Sprintf("affectation manuelle, %s", frActive(g.Active))), "")
	}
	d.fact("Lag", d.say(fmt.Sprintf("%d messages", g.Lag),
		fmt.Sprintf("%s %s", frInt(g.Lag), frPlural(g.Lag, "message", "messages"))), "")
	trend := d.say(g.Trend.Direction, frTrend(g.Trend.Direction))
	if g.Trend.Since != "" {
		trend += d.say(" since ", " depuis ") + g.Trend.Since
	}
	d.fact("Trend (6 h)", trend, "")
	if len(g.Topics) > 0 {
		t := g.Topics[0]
		most := d.say(fmt.Sprintf("%s: %d messages", t.Topic, t.Lag),
			fmt.Sprintf("%s : %s %s", t.Topic, frInt(t.Lag), frPlural(t.Lag, "message", "messages")))
		if t.Delay > 0 {
			most += d.say(", "+duration(t.Delay)+" behind", ", "+durationDays(t.Delay, "j")+" de retard")
		}
		d.fact("Most behind", most, t.Link)
	}
	if g.Without > 0 && g.Members > 0 {
		d.fact("Partitions without member", d.num(int64(g.Without)), "")
	}
	if g.Rebalances > 0 {
		d.fact("Rebalances (6 h)", d.num(int64(g.Rebalances)), "")
	}
	d.link("Group", g.Link)
	cause, ok := firstCause(g.Causes)
	if !ok {
		return ""
	}
	d.fact("What to look at", cause.Remedy, "")
	return cause.Evidence
}

// topic diagnoses the topic of a problem about topics that is the most affected.
func (a *AlertDiagnoser) topic(ctx context.Context, env Env, d *diagnosing, iss diag.Issue) string {
	if len(iss.Items) == 0 {
		d.issueFacts(iss)
		return ""
	}
	worst := iss.Items[0].Name
	var t struct {
		Partitions  int    `json:"partitions"`
		Replication int    `json:"replication"`
		MinISR      int    `json:"min_isr"`
		Offline     int    `json:"partitions_offline"`
		UnderMin    int    `json:"partitions_under_min_isr"`
		OutOfSync   int    `json:"partitions_out_of_sync"`
		Link        string `json:"link"`
		Readers     []struct {
			Group string `json:"group"`
			Lag   int64  `json:"lag"`
			Link  string `json:"link"`
		} `json:"readers_most_behind"`
		ReadersTotal int         `json:"readers_total"`
		Causes       []causeText `json:"causes"`
	}
	if !a.run(ctx, env, "diagnose_topic", map[string]any{"cluster": d.cluster, "topic": worst}, &t) {
		d.issueFacts(iss)
		return ""
	}
	if iss.Total > 1 {
		names := d.objectNames(iss, 3, true)
		d.fact("Topics", d.say(fmt.Sprintf("%d, the most affected first: %s", iss.Total, names),
			fmt.Sprintf("%s, les plus touchés d’abord : %s", frInt(iss.Total), names)), "")
	}
	d.fact("Topic", worst, t.Link)
	d.fact("Partitions", d.say(fmt.Sprintf("%d, replication %d, min.insync.replicas %d", t.Partitions, t.Replication, t.MinISR),
		fmt.Sprintf("%s, réplication %s, min.insync.replicas %s", frInt(t.Partitions), frInt(t.Replication), frInt(t.MinISR))), "")
	if t.Offline > 0 {
		d.fact("Without leader", d.num(int64(t.Offline)), "")
	}
	if t.UnderMin > 0 {
		d.fact("Below min.insync.replicas", d.num(int64(t.UnderMin)), "")
	}
	if t.OutOfSync > 0 {
		d.fact("Out of sync", d.num(int64(t.OutOfSync)), "")
	}
	if len(t.Readers) > 0 {
		r := t.Readers[0]
		d.fact("Readers", d.say(fmt.Sprintf("%d, the most behind: %s (%d messages)", t.ReadersTotal, r.Group, r.Lag),
			fmt.Sprintf("%s, le plus en retard : %s (%s %s)", frInt(t.ReadersTotal), r.Group, frInt(r.Lag), frPlural(r.Lag, "message", "messages"))), r.Link)
	}
	d.link("Topic", t.Link)
	cause, ok := firstCause(t.Causes)
	if !ok {
		return ""
	}
	d.fact("What to look at", cause.Remedy, "")
	return cause.Evidence
}

// issueFacts gives the figures the problem itself carries, for the kinds no
// diagnostic tool covers (late replicas, disks, collection), or when the tool
// could not answer. A loss of broker, host or rack has its own (lost).
func (d *diagnosing) issueFacts(iss diag.Issue) {
	c := iss.Counts
	home := "/c/" + esc(d.cluster)
	count := func(label string, n int64) {
		if n > 0 {
			d.fact(label, d.num(n), "")
		}
	}
	switch iss.Kind {
	case diag.KindBrokerMute:
		d.link("Broker", home+"/b/"+esc(iss.Subject))
		return
	case diag.KindLogDirOffline:
		d.link("Broker", home+"/b/"+esc(iss.Subject))
		d.first(iss, func(it diag.Item) {
			d.fact(d.say("Directory", "Répertoire"), it.Name, "")
		})
		return
	case diag.KindDiskFull, diag.KindDiskImbalance:
		d.first(iss, func(it diag.Item) {
			d.fact("Broker "+it.Name, d.say(fmt.Sprintf("%d%% used", it.Value), fmt.Sprintf("%s %% occupé", frInt(it.Value))), home+"/b/"+esc(it.Name))
		})
		return
	case diag.KindDiskSaturation:
		d.first(iss, func(it diag.Item) {
			d.fact("Broker "+it.Name, d.say("full in "+inHours(it.Value), "plein dans "+inHoursFR(it.Value)), home+"/b/"+esc(it.Name))
		})
		return
	case diag.KindHostDiskSaturation:
		d.first(iss, func(it diag.Item) {
			host, _, _ := strings.Cut(it.Name, " ")
			d.fact(it.Name, d.say("full in "+inHours(it.Value), "plein dans "+inHoursFR(it.Value)), home+"/m/"+esc(host))
		})
		return
	case diag.KindProducerSilent:
		d.first(iss, func(it diag.Item) {
			d.fact("Topic "+it.Name, d.say(
				fmt.Sprintf("nothing written for %s · usually %s msg/min", silentFor(it.Value, false), silentRate(it, false)),
				fmt.Sprintf("rien écrit depuis %s · %s msg/min d’habitude", silentFor(it.Value, true), silentRate(it, true))), home+"/t/"+esc(it.Name))
		})
		return
	case diag.KindRuleCrossed:
		d.plain = d.plainOf(iss, d.ruleFacts(iss, home))
		return
	case diag.KindCollectionFailed, diag.KindCollectionPartial, diag.KindStorageFailed:
		d.fact("Reason", iss.Subject, "")
		return
	case diag.KindClusterChanged:
		if c := iss.ClusterChange; c != nil {
			d.fact("Cluster id kept", c.Expected, "")
			d.fact("Cluster id answered", c.Received, "")
		}
		return
	case diag.KindReadingIncomplete:
		d.readingFacts(iss, home)
		return
	case diag.KindMetadataLogUnreadable:
		d.fact("Right missing", iss.Subject, "")
		d.fact("Reason", iss.Detail, "")
		return
	case diag.KindQuorumUnreadable:
		d.fact("Right missing", iss.Subject, "")
		return
	case diag.KindControllerLost:
		if q := iss.Quorum; q != nil && q.Unread {
			d.fact("Voters known", fmt.Sprintf("%d", q.Voters), "")
			d.fact("Voters answering", d.say("unknown: the quorum does not answer", "inconnu : le quorum ne répond pas"), "")
		} else if q != nil {
			d.fact("Voters answering", d.say(fmt.Sprintf("%d out of %d", q.Responding, q.Voters), fmt.Sprintf("%d sur %d", q.Responding, q.Voters)), "")
		}
		d.first(iss, func(it diag.Item) {
			when := d.say("silent", "muet")
			if it.Since > 0 {
				when = d.say("silent since ", "muet depuis ") + time.UnixMilli(it.Since).UTC().Format("2006-01-02 15:04 MST")
			}
			d.fact(d.say("Controller ", "Contrôleur ")+it.Name, when, "")
		})
		return
	case diag.KindMovePaused:
		d.fact("Reason", pauseSubject(d, iss.Subject), home+"/moves")
		d.link("Reassignments", home+"/moves")
		return
	case diag.KindReplayPaused:
		d.fact("Reason", iss.Subject, home+"/replays")
		d.link("Replays", home+"/replays")
		return
	case diag.KindConnectorFailed, diag.KindConnectUnreachable:
		// The subject is <connect cluster>/<connector>, or the Connect cluster alone.
		name, connector, _ := strings.Cut(iss.Subject, "/")
		path := home + "/connect/" + esc(name) + "/" + esc(connector)
		if connector == "" {
			path = home + "/connect"
		}
		if iss.Kind == diag.KindConnectorFailed {
			d.fact("Connector", iss.Subject, path)
			count("Failed tasks", int64(c.FailedTasks))
			d.fact("Trace", iss.Detail, "")
			d.link("Connector", path)
		} else {
			d.fact("Kafka Connect", name, path)
			d.fact("Reason", iss.Detail, "")
			d.link("Connect", path)
		}
		return
	case diag.KindConnectorDLQ, diag.KindConnectWorkerUnusable, diag.KindConnectTasksUnassigned:
		// The subject is <connect cluster>/<connector> or <connect cluster>/<worker>, or the Connect cluster alone.
		name, rest, _ := strings.Cut(iss.Subject, "/")
		if iss.Kind == diag.KindConnectorDLQ {
			path := home + "/connect/" + esc(name) + "/" + esc(rest)
			d.fact("Connector", iss.Subject, path)
			d.fact("Dead letter queue", iss.Detail, "")
			count("Entries in the last hour", c.DeadLetters)
			d.link("Connector", path)
			return
		}
		path := home + "/connect?" + url.Values{"connect": {name}, "health": {name}}.Encode()
		d.fact("Kafka Connect", name, path)
		if rest != "" {
			d.fact("Worker", rest, "")
		}
		if iss.Kind == diag.KindConnectWorkerUnusable {
			reason, cause, _ := strings.Cut(iss.Detail, ":")
			d.fact("Observed", d.workerReason(reason), "")
			count("Failed tasks", int64(c.FailedTasks))
			d.fact("Common cause", cause, "")
		} else {
			count("Tasks without a worker", int64(iss.Total))
		}
		d.link("Workers", path)
		return
	case diag.KindStoppedWithLag, diag.KindGrowingLag, diag.KindGroupLate, diag.KindRetentionRisk, diag.KindGroupStuck:
		d.fact("Groups", d.objectNames(iss, 3, false), "")
		count("Total lag", c.Lag)
		return
	case diag.KindRebalancing, diag.KindMemberLagging:
		d.fact("Groups", d.objectNames(iss, 3, false), "")
		return
	}
	if d.moreFacts(iss, home) {
		return
	}
	if iss.Kind == diag.KindOutOfISR && len(iss.Focus.Brokers) > 0 {
		d.fact("Brokers", d.brokerNames(iss.Focus.Brokers), "")
	}
	count("Partitions", int64(c.Partitions))
	count("Without leader", int64(c.Offline))
	count("Below min.insync.replicas", int64(c.UnderMinISR))
	count("Under-replicated", int64(c.UnderReplicated))
	if len(iss.Items) > 0 && diag.ItemsOf(iss.Kind) == diag.ItemsTopics {
		d.fact("Topics", d.objectNames(iss, 3, true), home+"/t/"+esc(iss.Items[0].Name))
	}
}

// inHours words a delay in hours: hours under two days, days after.
func inHours(h int64) string {
	if h < 48 {
		return fmt.Sprintf("%d h", max(h, 1))
	}
	return fmt.Sprintf("%d days", (h+12)/24)
}

// silentFor words a silence given in ms: minutes under an hour, hours and minutes under two
// days ("2 h 14 min"), days after.
func silentFor(ms int64, fr bool) string {
	mins := max(ms/60_000, 1)
	switch {
	case mins < 60:
		return fmt.Sprintf("%d min", mins)
	case mins < 48*60:
		return fmt.Sprintf("%d h %02d min", mins/60, mins%60)
	case fr:
		return fmt.Sprintf("%d jours", (mins+720)/1440)
	}
	return fmt.Sprintf("%d days", (mins+720)/1440)
}

// silentRate is the usual rate of a silent topic, in messages per minute, rounded.
func silentRate(it diag.Item, fr bool) string {
	if it.Reading == nil {
		return "?"
	}
	n := int64(math.Round(*it.Reading))
	if fr {
		return frInt(n)
	}
	return strconv.FormatInt(n, 10)
}

// pauseSubject says the reason of a pause: a refusal of Kafka (kafka:<CODE>) as « Kafka a refusé (CODE) », any other reason as it is.
func pauseSubject(d *diagnosing, subject string) string {
	if code, ok := strings.CutPrefix(subject, "kafka:"); ok {
		return d.say("Kafka refused (", "Kafka a refusé (") + code + ")"
	}
	return subject
}
