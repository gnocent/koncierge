package alerts

import (
	"fmt"
	"strings"
	"time"

	"koncierge/internal/config"
)

// templateValues are the values that a template of a channel names, drawn from the notification only (the
// content of Kafka messages never gets here). Any of them may be empty.
func templateValues(n Notification) map[string]string {
	items := strings.Join(n.Items, ", ")
	if n.more() > 0 && len(n.Items) > 0 {
		items += fmt.Sprintf(" and %d more", n.more())
	}
	switch {
	case n.Phase == PhaseDigest && n.Digest != nil:
		var parts []string
		for _, a := range n.Digest.Top {
			parts = append(parts, entryText(a.Kind, a.Subject, a.Items)+unmeasuredText(a.Unmeasured, a.Of, a.UnmeasuredSince))
		}
		for _, ev := range n.Digest.Events {
			parts = append(parts, fmt.Sprintf("%s %d", ev.Rule, ev.N))
		}
		items = strings.Join(parts, "; ")
		if n.Digest.More > 0 {
			items += fmt.Sprintf(" and %d more", n.Digest.More)
		}
	case n.Phase == PhaseReminder:
		var parts []string
		for _, a := range n.Alerts {
			parts = append(parts, entryText(a.Kind, a.Subject, a.Items)+unmeasuredText(a.Unmeasured, a.Total, a.UnmeasuredSince))
		}
		items = strings.Join(parts, "; ")
	case n.Phase == PhaseComment && n.Comment != nil:
		items = n.Comment.Text
	}
	since := ""
	if n.Since > 0 {
		since = time.UnixMilli(n.Since).UTC().Format(time.RFC3339)
	}
	todo := ""
	if n.Link != "" && n.Phase == PhaseStart {
		todo = n.Link
	}
	return map[string]string{
		"Titre":        n.Headline(),
		"Gravite":      n.Severity,
		"Cluster":      n.Cluster,
		"Type":         n.Kind,
		"Objets_liste": items,
		"Depuis":       since,
		"Lien":         n.Link,
		"Que_faire":    todo,
	}
}

// entryText is an alert in a list of a template: its kind, its subject and its objects (the types with several
// objects have no subject).
func entryText(kind, subject string, items []string) string {
	t := strings.TrimSpace(kind + " " + subject)
	if len(items) > 0 {
		t += " (" + strings.Join(items, ", ") + ")"
	}
	return t
}

// templateBody renders the body of a channel of type template. A template that does not parse (it was
// checked when saved, so this is a file edited by hand) gives the generic body: in doubt, the alert is sent.
func templateBody(src string, n Notification) ([]byte, error) {
	t, err := config.ParseTemplate(src)
	if err != nil {
		return genericBody(n)
	}
	return []byte(t.Render(templateValues(n))), nil
}
