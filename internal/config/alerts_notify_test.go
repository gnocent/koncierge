package config

import (
	"strings"
	"testing"
	"time"
)

func notifyDoc(body string) string {
	return "clusters:\n  - id: a\n    sim: small\nalerts:\n  notify:\n" + body
}

func TestAlertsNotifyIsReadAndChecked(t *testing.T) {
	cfg, err := Parse([]byte(notifyDoc(`    public_url: https://koncierge.exemple.local
    channels:
      - {channel: webhook, min_severity: severe, reminder: 15m}
      - {channel: "team:payments:mail", min_severity: warn, reminder: 1h}
      - {channel: mail}
`)))
	if err != nil {
		t.Fatal(err)
	}
	n := cfg.Alerts.Notify
	if n.PublicURL != "https://koncierge.exemple.local" || len(n.Channels) != 3 || n.Channels[0].Reminder != Delay(15*time.Minute) {
		t.Errorf("%+v", n)
	}
	for name, body := range map[string]string{
		"a path":              "    public_url: https://k.local/koncierge\n",
		"no scheme":           "    public_url: k.local\n",
		"a query":             "    public_url: https://k.local?x=1\n",
		"a wrong channel":     "    channels:\n      - {channel: slack}\n",
		"a team without kind": "    channels:\n      - {channel: \"team:payments\"}\n",
		"twice":               "    channels:\n      - {channel: webhook}\n      - {channel: webhook, min_severity: warn}\n",
		"a wrong severity":    "    channels:\n      - {channel: webhook, min_severity: critical}\n",
		"under 5 minutes":     "    channels:\n      - {channel: webhook, reminder: 1m}\n",
		"over a day":          "    channels:\n      - {channel: webhook, reminder: 25h}\n",
		"a number":            "    channels:\n      - {channel: webhook, reminder: 7}\n",
	} {
		if _, err := Parse([]byte(notifyDoc(body))); err == nil {
			t.Errorf("%s: accepted", name)
		} else if !strings.Contains(err.Error(), "alerts.notify") && !strings.Contains(err.Error(), "duration") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A root address with a slash is the same as without.
	if _, err := Parse([]byte(notifyDoc("    public_url: https://k.local/\n"))); err != nil {
		t.Errorf("a trailing slash: %v", err)
	}
}

// A channel of a team is named after the team, and a team may hold spaces and colons: whatever name the
// teams accept, its channels are accepted.
func TestNotifyChannelAcceptsAnyTeamName(t *testing.T) {
	doc := "teams:\n  - {name: \"Paiements Europe\", topics: ['^p']}\n  - {name: \"Run: Europe\", topics: ['^r']}\n" +
		notifyDoc("    channels:\n      - {channel: \"team:Paiements Europe:mail\", min_severity: warn}\n      - {channel: \"team:Paiements Europe:webhook\"}\n      - {channel: \"team:Run: Europe:mail\"}\n")
	cfg, err := Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Alerts.Notify.Channels) != 3 {
		t.Errorf("%+v", cfg.Alerts.Notify.Channels)
	}
	for name, ch := range map[string]string{"no team": "team::mail", "no kind": "team:Paiements Europe", "a space around": "team: Paiements:mail", "a control character": "team:a\tb:mail"} {
		if _, err := Parse([]byte(notifyDoc("    channels:\n      - {channel: \"" + strings.ReplaceAll(ch, "\t", `\t`) + "\"}\n"))); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
