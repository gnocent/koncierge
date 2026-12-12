package alerts

import (
	"testing"

	"koncierge/internal/config"
)

// The destination of a team channel is what the screen shows: the host of the webhook, never its path
// or its query (they hold the token), and the recipients of the mail.
func TestTheDestinationOfATeamChannelIsItsHostOrItsRecipients(t *testing.T) {
	r := newRig(t)
	tm := payments
	tm.Webhook.URL = "https://hooks.example.local:8443/services/T0/B1/secret?token=abc"
	tm.Mail.To = []string{"a@x", "b@x"}
	r.cfg.Mail = config.AlertMail{Addr: "127.0.0.1:2525", From: "k@example", To: []string{"oncall@example"}}
	r.e = New(r.cfg, r.st, r.clk, quiet())
	r.e.SetTeams([]config.Team{tm})
	if got := r.e.Destination(TeamChannel(tm.Name, ChannelWebhook)); got != "hooks.example.local:8443" {
		t.Errorf("webhook destination: %q", got)
	}
	if got := r.e.Destination(TeamChannel(tm.Name, ChannelMail)); got != "a@x, b@x" {
		t.Errorf("mail destination: %q", got)
	}
	if got := r.e.Destination("team:nobody:webhook"); got != "" {
		t.Errorf("unknown channel: %q", got)
	}
}
