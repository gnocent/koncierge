package alerts

import (
	"context"
	"errors"
	"strings"
	"testing"

	"koncierge/internal/config"
)

func teamsOf(names map[string][]string) []config.Team {
	var out []config.Team
	for n, to := range names {
		out = append(out, config.Team{Name: n, Mail: config.TeamMail{To: to}})
	}
	return out
}

func TestComposeChannelsAreResolvedToTheAddressesOfTheMoment(t *testing.T) {
	addr, _ := relayServer(t, "250 ok", false)
	e := relayEngine(t, addr)
	e.SetTeams(teamsOf(map[string][]string{"paiement": {"p@example", "ONCALL@example"}}))
	from, to, err := e.MailRecipients([]string{ChannelMail, TeamChannel("paiement", ChannelMail)})
	if err != nil || from != "k@example" || strings.Join(to, ",") != "oncall@example,p@example" {
		t.Fatalf("%q %v %v", from, to, err)
	}
	// the team changes while Koncierge runs: the next resolution reads it
	e.SetTeams(teamsOf(map[string][]string{"paiement": {"new@example"}}))
	if _, to, _ := e.MailRecipients([]string{TeamChannel("paiement", ChannelMail)}); strings.Join(to, ",") != "new@example" {
		t.Errorf("stale: %v", to)
	}
	// and the one that leaves means nothing any more
	e.SetTeams(nil)
	if _, _, err := e.MailRecipients([]string{TeamChannel("paiement", ChannelMail)}); !errors.Is(err, errNoChannel) {
		t.Errorf("err %v", err)
	}
}

func TestComposeRefusesWhatIsNotAConfiguredMailChannel(t *testing.T) {
	addr, got := relayServer(t, "250 ok", false)
	e := relayEngine(t, addr)
	for name, chs := range map[string][]string{
		"webhook": {ChannelWebhook}, "unknown": {"team:x:mail"}, "other": {"sms"}, "none": nil,
	} {
		res, err := e.SendMail(context.Background(), chs, func(string, []string) ([]byte, error) { return []byte("x"), nil })
		if err == nil || res.State != "" {
			t.Errorf("%s: %v %+v", name, err, res)
		}
	}
	select {
	case m := <-got:
		t.Errorf("a mail went: %q", m)
	default:
	}
	// no relay at all
	r := newRig(t)
	r.cfg.Mail = config.AlertMail{}
	if _, _, err := New(r.cfg, r.st, r.clk, nil).MailRecipients([]string{ChannelMail}); !errors.Is(err, errNoChannel) {
		t.Errorf("no relay: %v", err)
	}
}

func TestComposeTooManyAddresses(t *testing.T) {
	addr, _ := relayServer(t, "250 ok", false)
	e := relayEngine(t, addr)
	var many []string
	for i := 0; i <= MaxMailRecipients; i++ {
		many = append(many, string(rune('a'+i))+"@example")
	}
	e.SetTeams(teamsOf(map[string][]string{"t": many}))
	if _, _, err := e.MailRecipients([]string{TeamChannel("t", ChannelMail)}); !errors.Is(err, ErrTooManyAddrs) {
		t.Errorf("err %v", err)
	}
}

func TestComposeSendMailStates(t *testing.T) {
	build := func(from string, to []string) ([]byte, error) {
		return []byte("From: " + from + "\r\nTo: " + strings.Join(to, ", ") + "\r\n\r\nbody\r\n"), nil
	}
	for _, c := range []struct {
		name, rcpt string
		cut        bool
		state      string
		reason     string
		sent       bool
	}{
		{"sent", "250 ok", false, MailSent, "", true},
		{"refused", "550 no such user", false, MailFailed, ReasonSMTP, false},
		{"unknown", "250 ok", true, MailUnknown, ReasonOther, true},
	} {
		addr, got := relayServer(t, c.rcpt, c.cut)
		res, err := relayEngine(t, addr).SendMail(context.Background(), []string{ChannelMail}, build)
		if wantCode := map[bool]int{true: 550}[c.rcpt[:3] == "550"]; res.RefusedCode != wantCode || (wantCode != 0 && res.Refused != "oncall@example") {
			t.Errorf("%s: refused %q %d", c.name, res.Refused, res.RefusedCode)
		}
		if err != nil || res.State != c.state || res.Reason != c.reason || strings.Join(res.To, ",") != "oncall@example" {
			t.Errorf("%s: %v %+v", c.name, err, res)
		}
		select {
		case m := <-got:
			if !c.sent || !strings.Contains(m, "To: oncall@example\r\n") {
				t.Errorf("%s: content %q", c.name, m)
			}
		default:
			if c.sent {
				t.Errorf("%s: nothing sent", c.name)
			}
		}
	}
}

func TestComposeABuildErrorSendsNothing(t *testing.T) {
	addr, got := relayServer(t, "250 ok", false)
	_, err := relayEngine(t, addr).SendMail(context.Background(), []string{ChannelMail}, func(string, []string) ([]byte, error) { return nil, errors.New("no") })
	if err == nil || len(got) != 0 {
		t.Errorf("%v", err)
	}
}
