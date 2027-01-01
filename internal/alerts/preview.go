package alerts

import (
	"cmp"
	"errors"
	"strings"
	"time"

	"koncierge/internal/config"
)

// sample is the example that a preview is rendered on: nothing real, nothing sent.
func (e *Engine) sample() Notification {
	at := e.clk.Now().UnixMilli()
	n := Notification{Cluster: "kafka-prod-par1", ID: "retention_risk:sample", Kind: "retention_risk", Severity: "severe",
		Subject: "audit.events", Phase: PhaseStart, Since: at - int64(40*time.Minute/time.Millisecond), At: at, Total: 3,
		Items: []string{"reporting-batch-nightly", "audit.events"}, Lang: e.lang,
		Diagnosis: &Diagnosis{Summary: "A reader is catching up: it should be done around 05:40."}}
	if e.lang == "fr" {
		n.Diagnosis.Summary = "Un lecteur rattrape son retard : il aura fini vers 05:40."
	}
	if base := e.PublicURL(); base != "" {
		n.Link = base + "/c/" + n.Cluster + "/alerts"
	}
	return n
}

// Preview renders the example for a type of channel, with the template for the type template. A template that
// does not hold is a *config.TemplateError; a type that does not exist, ErrUnknownKind.
func (e *Engine) Preview(kind, template string) (string, error) {
	switch kind {
	case "", "generic", "teams", "mattermost":
	case "template":
		if _, err := config.ParseTemplate(template); err != nil {
			return "", err
		}
	default:
		return "", ErrUnknownKind
	}
	body, err := webhookBodyOf(kind, template, e.sample())
	return string(body), err
}

// PreviewText is the same example as its reader sees it: the headline and the lines that follow it, without the link.
// A template says what it wants: its example is body, what it renders, under no headline.
func (e *Engine) PreviewText(kind, body string) (title string, lines []string) {
	if kind == "template" {
		return "", strings.Split(body, "\n")
	}
	n := e.sample()
	head, text := n.Headline(), n.body()
	if kind == "teams" || kind == "mattermost" { // read by people: the clear text
		head, text = n.sayHeadline(), n.sayBody()
	}
	title, lines = head, []string{}
	if rest := strings.TrimSpace(strings.TrimPrefix(text, title)); rest != "" {
		lines = strings.Split(rest, "\n")
	}
	return title, lines
}

// TextFor is the text of a line of the queue of a channel as it will leave, link included: the clear text for the mail, Teams and
// Mattermost, whose line has no language of its own, the text of the codes for the others.
func (e *Engine) TextFor(channel string, n Notification) string {
	kind, _, _ := e.ChannelKind(channel)
	if channel == ChannelMail || strings.HasSuffix(channel, ":"+ChannelMail) || kind == "teams" || kind == "mattermost" {
		n.Lang = cmp.Or(n.Lang, e.lang)
		return n.clearText()
	}
	return n.Text()
}

// ErrUnknownKind is the answer of Preview to a type of channel that does not exist.
var ErrUnknownKind = errors.New("unknown channel type")
