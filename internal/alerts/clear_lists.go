package alerts

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"koncierge/internal/words"
)

// The clear text of the messages that list: the reminder, the digest, the approval and the events.

// clearName is a kind of problem and, when it is said, its subject: "Seuil franchi, retard-commandes".
func clearName(kind, subject string, fr bool) string {
	name, known := words.KindOf(kind, fr)
	if !known {
		name = kind
	}
	if kind == "rule_crossed" {
		subject = thresholdName(subject, fr)
	}
	if subject != "" && (subjected[kind] || !known) {
		name += ", " + subject
	}
	return name
}

// thresholdName says a threshold that ships by its name ("écritures lentes"), and one written by a person as it is.
func thresholdName(subject string, fr bool) string {
	if name, ok := words.ThresholdOf(subject, fr); ok {
		return lowerFirst(name)
	}
	return subject
}

// level is a gravity in words; a gravity that is not known is said as it is, none is "for info".
func level(sev string, fr bool) string {
	if sev == "" {
		sev = "info"
	}
	if l, ok := words.LevelOf(sev, fr); ok {
		return l
	}
	return sev
}

// moreOf says the objects that a list does not name.
func moreOf(n int, fr bool) string {
	if fr {
		return " et " + strconv.Itoa(n) + " de plus"
	}
	return " and " + strconv.Itoa(n) + " more"
}

// clearItems says the first objects and how many are left.
func clearItems(items []string, total int, kind, subject, scope string, fr bool) string {
	if len(items) == 0 || (len(items) == 1 && total <= 1 && items[0] == subject && subjected[kind]) {
		return "" // the name already says it: "Broker muet, 7"
	}
	s := " (" + named(items, objectWord(kind, scope))
	if total > len(items) {
		s += moreOf(total-len(items), fr)
	}
	return s + ")"
}

// clearUnmeasured ends the line of an alert that is no longer measured.
func clearUnmeasured(n, total int, since, ref int64, fr bool) string {
	switch {
	case n <= 0:
		return ""
	case n < total && fr:
		return fmt.Sprintf(", %d sur %d plus mesuré", n, total)
	case n < total:
		return fmt.Sprintf(", %d of %d no longer measured", n, total)
	case since > 0 && fr:
		return ", plus mesuré depuis le " + clearWhen(since, ref, true)
	case since > 0:
		return ", not measured since " + clearWhen(since, ref, false)
	case fr:
		return ", plus mesuré"
	}
	return ", no longer measured"
}

// linkedText says the linked alerts that a channel does not know.
func linkedText(n int, fr bool) string {
	switch {
	case n == 1 && fr:
		return "et 1 alerte liée"
	case n == 1:
		return "and 1 linked alert"
	case fr:
		return "et " + strconv.Itoa(n) + " alertes liées"
	}
	return "and " + strconv.Itoa(n) + " linked alerts"
}

func (n Notification) clearReminderHeadline(fr bool) string {
	one := len(n.Alerts) == 1
	what := fmt.Sprintf("%d alertes que personne n’a prises", len(n.Alerts))
	switch {
	case fr && one:
		what = "1 alerte que personne n’a prise"
	case one:
		what = "1 alert nobody has taken"
	case !fr:
		what = fmt.Sprintf("%d alerts nobody has taken", len(n.Alerts))
	}
	return "[" + level(n.Severity, fr) + "] " + n.Cluster + colon(fr) + what
}

func (n Notification) clearReminderBody(fr bool) string {
	var b strings.Builder
	for _, a := range n.Alerts {
		b.WriteString("\n- [" + level(a.Severity, fr) + "] " + clearName(a.Kind, a.Subject, fr))
		b.WriteString(clearItems(a.Items[:min(eventItems, len(a.Items))], a.Total, a.Kind, a.Subject, a.Scope, fr))
		if fr {
			b.WriteString(", depuis le " + clearWhen(a.Since, n.At, true))
		} else {
			b.WriteString(", since " + clearWhen(a.Since, n.At, false))
		}
		b.WriteString(clearUnmeasured(a.Unmeasured, a.Total, a.UnmeasuredSince, n.At, fr))
		if a.Linked > 0 {
			b.WriteString(" " + linkedText(a.Linked, fr))
		}
		if a.Link != "" {
			b.WriteString(colon(fr) + a.Link)
		}
	}
	return b.String()
}

func (n Notification) clearDigestHeadline(fr bool) string {
	count, what := n.Total, "alert"
	if fr {
		what = "alerte"
	}
	if n.Total == 0 && n.Digest != nil {
		count = 0
		for _, ev := range n.Digest.Events {
			count += ev.N
		}
		what = map[bool]string{true: "événement", false: "event"}[fr]
	}
	plural := count != 1
	kept := " kept by the cap"
	if fr {
		kept = " gardée par le plafond"
		if what == "événement" {
			kept = " gardé par le plafond"
		}
	}
	if plural {
		what += "s"
		if fr {
			kept = map[string]string{" gardé par le plafond": " gardés par le plafond", " gardée par le plafond": " gardées par le plafond"}[kept]
		}
	}
	s := fmt.Sprintf("[%s] %s%s%d %s%s", level(n.Severity, fr), n.Cluster, colon(fr), count, what, kept)
	if d := n.Digest; d != nil {
		if d.Hour != 0 {
			from, to := time.UnixMilli(d.Hour).UTC().Format("15:04"), time.UnixMilli(d.Hour).UTC().Add(time.Hour).Format("15:04")
			if fr {
				s += ", de " + from + " à " + to + " UTC"
			} else {
				s += ", " + from + " to " + to + " UTC"
			}
		}
		if d.Cap > 0 && fr {
			s += fmt.Sprintf(", %d messages par heure au plus", d.Cap)
		} else if d.Cap > 0 {
			s += fmt.Sprintf(", %d messages per hour at most", d.Cap)
		}
	}
	return s
}

func (n Notification) clearDigestBody(fr bool) string {
	d := n.Digest
	if d == nil {
		return ""
	}
	var b strings.Builder
	if len(d.Types) > 0 {
		var parts []string
		for _, t := range d.Types[:min(3, len(d.Types))] {
			name, ok := words.KindOf(t.Kind, fr)
			if !ok {
				name = t.Kind
			}
			parts = append(parts, name+" "+strconv.Itoa(t.N))
		}
		b.WriteString("\n" + map[bool]string{true: "Par problème : ", false: "By problem: "}[fr] + strings.Join(parts, ", "))
		if k := len(d.Types) - 3; k > 0 {
			alerts := map[bool]string{true: "alertes", false: "alerts"}[fr]
			if d.Others == 1 {
				alerts = alerts[:len(alerts)-1]
			}
			switch {
			case fr && k == 1:
				fmt.Fprintf(&b, " et 1 autre problème (%d %s)", d.Others, alerts)
			case fr:
				fmt.Fprintf(&b, " et %d autres problèmes (%d %s)", k, d.Others, alerts)
			case k == 1:
				fmt.Fprintf(&b, " and 1 more problem (%d %s)", d.Others, alerts)
			default:
				fmt.Fprintf(&b, " and %d more problems (%d %s)", k, d.Others, alerts)
			}
		}
	}
	if len(d.Top) > 0 {
		b.WriteString("\n" + map[bool]string{true: "Les plus graves :", false: "Most severe:"}[fr])
		for _, a := range d.Top {
			p := "[" + level(a.Severity, fr) + "] " + clearName(a.Kind, a.Subject, fr) + clearItems(a.Items, max(a.Total, len(a.Items)), a.Kind, a.Subject, a.Scope, fr)
			p += clearUnmeasured(a.Unmeasured, a.Of, a.UnmeasuredSince, n.At, fr)
			if a.Ended {
				p += map[bool]string{true: ", terminée", false: ", over"}[fr]
			}
			b.WriteString("\n- " + p)
		}
		if d.More > 0 {
			b.WriteString("\n-" + moreOf(d.More, fr))
		}
	}
	var rest strings.Builder
	if d.Ended > 0 {
		rest.WriteString("\n" + map[bool]string{true: "Terminées : ", false: "Over: "}[fr] + strconv.Itoa(d.Ended))
	}
	if len(d.Events) > 0 {
		var parts []string
		for _, ev := range d.Events {
			parts = append(parts, fmt.Sprintf("%s %d", ev.Rule, ev.N))
		}
		rest.WriteString("\n" + map[bool]string{true: "Événements : ", false: "Events: "}[fr] + strings.Join(parts, ", "))
	}
	if d.Linked > 0 {
		rest.WriteString("\n" + linkedText(d.Linked, fr))
	}
	if len(d.Top) > 0 && rest.Len() > 0 {
		b.WriteString("\n") // a line right after a list belongs to its last item, where Markdown is read
	}
	return b.String() + rest.String()
}

// lowerFirst makes the name of a gesture fit in a sentence, but leaves an acronym alone.
func lowerFirst(s string) string {
	r := []rune(s)
	if len(r) > 1 && unicode.IsUpper(r[0]) && !unicode.IsUpper(r[1]) {
		r[0] = unicode.ToLower(r[0])
	}
	return string(r)
}

func (n Notification) clearApprovalHeadline(fr bool) string {
	a := n.Approval
	if a == nil {
		return n.Headline()
	}
	state := a.State
	if a.State == ApprovalFailed && a.Unknown {
		state = "unknown"
	}
	st, ok := words.ApprovalOf(state, fr)
	if !ok {
		st = a.State
	}
	what := a.Kind
	gesture := a.Kind
	if a.Gesture != "" {
		gesture = a.Gesture
	}
	if g, ok := words.GestureOf(gesture, fr); ok {
		what = lowerFirst(g)
	}
	if a.Target != "" {
		what += ", " + a.Target
	}
	return n.Cluster + colon(fr) + st + colon(fr) + what
}

func (n Notification) clearApprovalBody(fr bool) string {
	a := n.Approval
	if a == nil {
		return ""
	}
	var b strings.Builder
	if fr {
		b.WriteString("\nDemandée par " + a.Author)
		if a.DecidedBy != "" {
			b.WriteString(", décidée par " + a.DecidedBy)
		}
	} else {
		b.WriteString("\nRequested by " + a.Author)
		if a.DecidedBy != "" {
			b.WriteString(", decided by " + a.DecidedBy)
		}
	}
	if a.Reason != "" {
		b.WriteString("\n" + map[bool]string{true: "Motif", false: "Reason"}[fr] + colon(fr) + a.Reason)
	}
	if a.DecisionReason != "" {
		b.WriteString("\n" + map[bool]string{true: "Décision", false: "Decision"}[fr] + colon(fr) + a.DecisionReason)
	}
	if a.State == ApprovalFailed && a.Unknown {
		b.WriteString("\n" + map[bool]string{
			true:  "Résultat inconnu, la demande a peut-être été exécutée : vérifiez le cluster avant de la refaire.",
			false: "Result unknown, the request may have run: check the cluster before asking again.",
		}[fr])
	}
	return b.String()
}

// clearEventLine is the line of a batch of events, as eventLine says it, with the names of the screen: the type of an event
// that has no phrase, and "Consumer group" where the phrases say "group".
func (n Notification) clearEventLine() string {
	fr := n.Lang == "fr"
	lang := map[bool]string{true: "fr", false: "en"}[fr]
	at := func(ms int64) string { return time.UnixMilli(ms).UTC().Format("15:04") }
	list := strings.Join(n.Items, ", ")
	var names []string
	for _, t := range n.EventTypes {
		name, ok := words.EventOf(t, fr)
		if !ok {
			name = t
		}
		names = append(names, name)
	}
	var p phrase
	var known bool
	if len(n.EventTypes) == 1 {
		p, known = eventPhrases[lang][n.EventTypes[0]]
		group := strings.NewReplacer("Groupe ", "Consumer group ", "groupes ", "consumer groups ")
		if !fr {
			group = strings.NewReplacer("Group ", "Consumer group ", "groups ", "consumer groups ")
		}
		p = phrase{group.Replace(p.one), group.Replace(p.many)}
	}
	var what string
	switch {
	case n.Total > 1 && known:
		what = fmt.Sprintf("%d %s", n.Total, p.many)
	case n.Total > 1 && fr:
		what = fmt.Sprintf("%d événements (%s)", n.Total, strings.Join(names, ", "))
	case n.Total > 1:
		what = fmt.Sprintf("%d events (%s)", n.Total, strings.Join(names, ", "))
	case known:
		what = fmt.Sprintf(p.one, list)
	case fr:
		what = fmt.Sprintf("Événement %s : %s", strings.Join(names, ", "), list)
	default:
		what = fmt.Sprintf("Event %s: %s", strings.Join(names, ", "), list)
	}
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
		line += colon(fr) + list
		if more := n.more(); more > 0 && fr {
			line += fmt.Sprintf(" et %d autre%s", more, plural(more))
		} else if more > 0 {
			line += fmt.Sprintf(" and %d other%s", more, plural(more))
		}
	}
	return line + eventOrigin(n.By, fr)
}
