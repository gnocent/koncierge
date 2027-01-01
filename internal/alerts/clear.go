package alerts

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/words"
)

// The clear text is what the mails, Teams and Mattermost say: the names that the screens give, in the language of the assistant,
// with the dates and the numbers of the reader. The old text (Headline, body, Text) stays for the generic webhook, the templates,
// the export and the audit, which read the codes.

// subjected are the kinds whose subject is said: for the others it is a code (kafka:…, 503, unknown).
var subjected = map[string]bool{
	"rack_lost": true, "machine_lost": true, "broker_lost": true, "broker_fenced": true, "broker_mute": true, "log_dir_offline": true,
	"connector_failed": true, "connector_dlq": true, "connect_unreachable": true, "connect_worker_unusable": true,
	"connect_tasks_unassigned": true, "rule_crossed": true,
}

// pageLink is a link of the comment of the assistant to a page of Koncierge, [broker 11](/c/prod/b/11): a mail opens none, it keeps the words.
var pageLink = regexp.MustCompile(`\[([^\[\]\n]+)\]\(/[^()\s]*\)`)

// colon is the punctuation before what follows a title: a space before it in French.
func colon(fr bool) string {
	if fr {
		return " : "
	}
	return ": "
}

// clearWhen says a date as the mail does: 30/12 à 19:41 UTC, with the year when it is not the one of ref (ms).
func clearWhen(ms, ref int64, fr bool) string {
	t := time.UnixMilli(ms).UTC()
	day := t.Format("02/01")
	if ref != 0 && t.Year() != time.UnixMilli(ref).UTC().Year() {
		day = t.Format("02/01/2006")
	}
	at := " at "
	if fr {
		at = " à "
	}
	return day + at + t.Format("15:04") + " UTC"
}

// num writes a count with its thousands apart: 1 234 in French (narrow no-break space), 1,234 in English.
func num(n int, fr bool) string {
	s := strconv.Itoa(n)
	sep := ","
	if fr {
		sep = "\u202f"
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + sep + s[i:]
	}
	return s
}

// objectWord is what the objects of a problem are (broker, host, group or topic), empty when it is not known.
func objectWord(kind, scope string) string {
	if kind == "rule_crossed" {
		return scope
	}
	return words.ObjectOf(kind)
}

// named says the objects, a broker with its word since a number alone tells nothing: "broker 3", "brokers 1, 3, 5".
func named(items []string, word string) string {
	s := strings.Join(items, ", ")
	if word != "broker" || slices.ContainsFunc(items, func(i string) bool { return i == "" || strings.Trim(i, "0123456789") != "" }) {
		return s
	}
	if len(items) == 1 {
		return "broker " + s
	}
	return "brokers " + s
}

// clearObjects is what the title says of the objects: the name when there is one, else how many ("4 consumer groups");
// nothing when the word for them is not known.
func (n Notification) clearObjects(fr bool) string {
	word := objectWord(n.Kind, n.Scope)
	count := len(n.Items) + n.more()
	if word == "" || count <= 0 {
		return ""
	}
	if count == 1 && len(n.Items) == 1 {
		if n.Items[0] == n.Subject && subjected[n.Kind] {
			return "" // the title already says it: "Broker muet, 7"
		}
		return named(n.Items, word)
	}
	plural := map[string][2]string{
		"broker": {"broker", "brokers"}, "host": {"machine", "machines"}, "group": {"consumer group", "consumer groups"}, "topic": {"topic", "topics"},
	}[word]
	if plural[0] == "" {
		return ""
	}
	if count == 1 {
		return "1 " + plural[0]
	}
	return num(count, fr) + " " + plural[1]
}

// clearTitle is the title of a start: [gravity] cluster : Name, subject (objects).
func (n Notification) clearTitle(fr bool) string {
	lvl, ok := words.LevelOf(n.Severity, fr)
	if !ok {
		lvl = n.Severity
	}
	return n.clearTitleWith(lvl, fr)
}

func (n Notification) clearTitleWith(lvl string, fr bool) string {
	var b strings.Builder
	b.WriteString("[" + lvl + "] " + n.Cluster + colon(fr) + clearName(n.Kind, n.Subject, fr))
	if o := n.clearObjects(fr); o != "" {
		b.WriteString(" (" + o + ")")
	}
	return b.String()
}

// clearHeadline is the line of a notification in clear words.
func (n Notification) clearHeadline() string {
	fr := n.Lang == "fr"
	switch n.Phase {
	case PhaseTrial:
		when := "on " + clearWhen(n.At, n.At, false)
		if fr {
			when = "le " + clearWhen(n.At, n.At, true)
		}
		if fr {
			return "Koncierge : message d’essai envoyé " + when + ", ce n’est pas une alerte"
		}
		return "Koncierge: test message sent " + when + ", not an alert"
	case PhaseStart:
		return n.clearTitle(fr)
	case PhaseEnd:
		over := "Over"
		if fr {
			over = "Terminé"
		}
		return n.clearTitleWith(over, fr)
	case PhaseComment:
		if fr {
			return n.clearTitle(fr) + ", commentaire de l’assistant"
		}
		return n.clearTitle(fr) + ", assistant comment"
	case PhaseDigest:
		return n.clearDigestHeadline(fr)
	case PhaseReminder:
		return n.clearReminderHeadline(fr)
	case PhaseApproval:
		return n.clearApprovalHeadline(fr)
	case PhaseEvent:
		return n.clearEventLine()
	}
	return n.Headline()
}

// clearBody is the text of a notification in clear words, before its link.
func (n Notification) clearBody() string {
	fr := n.Lang == "fr"
	head := n.clearHeadline()
	var b strings.Builder
	b.WriteString(head)
	switch n.Phase {
	case PhaseStart:
		if w := n.WasLinked; w != nil {
			what := strings.TrimSpace(n.linkedName(w, fr) + " " + w.Subject)
			switch {
			case fr && w.Ended:
				fmt.Fprintf(&b, "\nCoïncide avec %s, terminé", what)
			case fr:
				fmt.Fprintf(&b, "\nCoïncide avec %s", what)
			case w.Ended:
				fmt.Fprintf(&b, "\nCoincides with %s, which is over", what)
			default:
				fmt.Fprintf(&b, "\nCoincides with %s", what)
			}
		}
		b.WriteString(n.clearDiagnosis(fr))
		switch {
		case n.Since <= 0: // no line without a start: the epoch is not a date to tell
		case fr:
			b.WriteString("\n\nDepuis le " + clearWhen(n.Since, n.At, true))
		default:
			b.WriteString("\n\nSince " + clearWhen(n.Since, n.At, false))
		}
	case PhaseEnd:
		switch {
		case n.Since <= 0: // no start known: the end alone
			if fr {
				b.WriteString("\n\nTerminé le " + clearWhen(n.At, n.At, true))
			} else {
				b.WriteString("\n\nEnded on " + clearWhen(n.At, n.At, false))
			}
		case fr:
			b.WriteString("\n\nDu " + clearWhen(n.Since, n.At, true) + " au " + clearWhen(n.At, n.At, true))
		default:
			b.WriteString("\n\nFrom " + clearWhen(n.Since, n.At, false) + " to " + clearWhen(n.At, n.At, false))
		}
	case PhaseTrial, PhaseEvent:
	case PhaseDigest:
		b.WriteString(n.clearDigestBody(fr))
	case PhaseReminder:
		b.WriteString(n.clearReminderBody(fr))
	case PhaseApproval:
		b.WriteString(n.clearApprovalBody(fr))
	case PhaseComment:
		if c := n.Comment; c != nil {
			fmt.Fprintf(&b, "\nAssistant · %s%s%s", c.Model, colon(fr), pageLink.ReplaceAllString(c.Text, "$1"))
		}
	default:
		return n.body()
	}
	return b.String()
}

// linkedName is the name of the kind of the root that an alert coincided with.
func (n Notification) linkedName(w *WasLinked, fr bool) string {
	if name, ok := words.KindOf(w.Kind, fr); ok {
		return name
	}
	return w.Kind
}

// clearDiagnosis is the summary and the figures of a start. A threshold says them in clear words (Plain); without them
// (a message queued before they existed) it says neither the summary nor the rule, only the objects.
func (n Notification) clearDiagnosis(fr bool) string {
	d := n.Diagnosis
	if d == nil {
		return ""
	}
	summary, facts := d.Summary, d.Facts
	if n.Kind == "rule_crossed" {
		summary, facts = "", nil
		for _, f := range d.Facts {
			if f.Label != "Rule" && f.Label != "Règle" {
				facts = append(facts, f)
			}
		}
		if p := n.Plain; p != nil {
			summary, facts = p.Summary, p.Facts
		}
	}
	var b strings.Builder
	if summary != "" {
		b.WriteString("\n" + summary)
	}
	for _, f := range facts {
		label := f.Label
		switch label {
		case "Groupe", "Group":
			label = "Consumer group"
		case "Groupes", "Groups":
			label = "Consumer groups"
		}
		b.WriteString("\n- " + label + colon(fr) + f.Value)
	}
	return b.String()
}

// listItem is a line of a list, as Koncierge or the assistant writes it.
var listItem = regexp.MustCompile(`^\s*([-*+•]|\d+[.)])\s`)

// clearText is the clear text with its link, always the last line; after a list a blank line keeps it out of the last item,
// where Markdown is read.
func (n Notification) clearText() string {
	body := n.sayBody()
	if n.Link == "" {
		return body
	}
	if listItem.MatchString(body[strings.LastIndexByte(body, '\n')+1:]) {
		body += "\n"
	}
	return body + "\n" + n.Link
}

// sayHeadline and sayBody are what leaves: the clear text, with its French typography held (see held).
func (n Notification) sayHeadline() string { return n.held(n.clearHeadline()) }
func (n Notification) sayBody() string     { return n.held(n.clearBody()) }

func (n Notification) held(s string) string {
	if n.Lang == "fr" {
		return held(s)
	}
	return s
}

var heldBefore = strings.NewReplacer(" :", "\u00a0:", " ;", "\u00a0;", " %", "\u00a0%", " !", "\u00a0!", " ?", "\u00a0?", "« ", "«\u00a0", " »", "\u00a0»")

// held keeps the signs of French punctuation with the word they follow: a no-break space before « : », « ; », « % », « ! »,
// « ? » and « » », after « « ». Only a sign that follows a space is touched, so an address (https://…) stays as it is.
func held(s string) string { return heldBefore.Replace(s) }
