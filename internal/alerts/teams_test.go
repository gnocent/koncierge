package alerts

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// hook is a webhook that remembers what it received.
type hook struct {
	*httptest.Server
	mu   sync.Mutex
	got  []Notification
	code int
}

func newHook(t *testing.T) *hook {
	t.Helper()
	h := &hook{code: 200}
	h.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		var n Notification
		body, _ := io.ReadAll(q.Body)
		if err := json.Unmarshal(body, &n); err != nil {
			t.Errorf("payload: %v", err)
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.code == 200 {
			h.got = append(h.got, n)
		}
		w.WriteHeader(h.code)
	}))
	t.Cleanup(h.Close)
	return h
}

func (h *hook) setCode(code int) {
	h.mu.Lock()
	h.code = code
	h.mu.Unlock()
}

// phases lists what it received, as "id:phase".
func (h *hook) phases() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for _, n := range h.got {
		out = append(out, n.ID+":"+n.Phase)
	}
	return strings.Join(out, " ")
}

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

var (
	payments = config.Team{Name: "payments", Topics: []string{`^payments\.`}, Groups: []string{`^payments-`}}
	offline  = func(topics ...string) diag.Issue {
		iss := diag.Issue{ID: diag.KindOffline, Kind: diag.KindOffline, Severity: diag.Severe, Total: len(topics)}
		for _, name := range topics {
			iss.Items = append(iss.Items, diag.Item{Name: name, Value: 1})
		}
		return iss
	}
)

// An alert on the topic of a team goes to the webhook of the team and to the
// global one; one on a topic that nobody owns goes to the global one only.
func TestAnAlertOnATopicOfATeamGoesToItsWebhookAndTheGlobalOne(t *testing.T) {
	r := newRig(t)
	team := newHook(t)
	tm := payments
	tm.Webhook.URL = team.URL
	r.e.SetTeams([]config.Team{tm})
	if got := fmt.Sprint(r.e.Channels()); got != "[webhook team:payments:webhook]" {
		t.Fatalf("channels: %s", got)
	}
	// The second alert has nothing of the team in it: the global channel hears it, the team does not.
	elsewhere := diag.Issue{ID: "machine_lost:kafka-b", Kind: diag.KindMachineLost, Severity: diag.Severe, Subject: "kafka-b", Total: 1,
		Items: []diag.Item{{Name: "clickstream", Value: 3}}}
	r.confirm(offline("payments.in", "clickstream"), elsewhere)
	if g, p := r.phases(), team.phases(); g != "machine_lost:kafka-b:start partitions_offline:start" && g != "partitions_offline:start machine_lost:kafka-b:start" || p != "partitions_offline:start" {
		t.Fatalf("global %q, team %q", g, p)
	}
	// The end goes the same way.
	r.clk.Advance(time.Minute)
	r.tick()
	r.clk.Advance(3 * time.Minute)
	r.tick()
	if g, p := r.phases(), team.phases(); !strings.Contains(g, "machine_lost:kafka-b:end") || p != "partitions_offline:start partitions_offline:end" {
		t.Errorf("global %q, team %q", g, p)
	}
}

func TestAnAlertOnAGroupOfATeamGoesToItsWebhook(t *testing.T) {
	r := newRig(t)
	team := newHook(t)
	tm := payments
	tm.Webhook.URL = team.URL
	r.e.SetTeams([]config.Team{tm})
	r.confirm(stopped(diag.Warn, "billing"))
	if p := team.phases(); p != "" {
		t.Fatalf("a group of nobody: %q", p)
	}
	r.confirm(stopped(diag.Warn, "billing", "payments-svc"))
	if p := team.phases(); p != "stopped_with_lag:start" {
		t.Errorf("team: %q", p)
	}
}

// The items of a disk alert are brokers: a pattern that matches everything
// does not make the broker 1 a topic of the team.
func TestTheItemsOfAKindWithoutTopicsAreNotOwned(t *testing.T) {
	r := newRig(t)
	team := newHook(t)
	r.e.SetTeams([]config.Team{{Name: "all", Topics: []string{`.`}, Groups: []string{`.`}, Webhook: config.AlertWebhook{URL: team.URL}}})
	r.confirm(diag.Issue{ID: diag.KindDiskFull, Kind: diag.KindDiskFull, Severity: diag.Warn, Total: 1, Items: []diag.Item{{Name: "1", Value: 90}}})
	if g, p := r.phases(), team.phases(); g != "disk_full:start" || p != "" {
		t.Errorf("global %q, team %q", g, p)
	}
}

// The first team of the file that owns a topic is the one that hears of it,
// whatever the other teams' patterns say; an alert that touches the topics of
// two teams is heard by both.
func TestEveryTeamTouchedHears(t *testing.T) {
	r := newRig(t)
	a, b, c := newHook(t), newHook(t), newHook(t)
	r.e.SetTeams([]config.Team{
		{Name: "a", Topics: []string{`^x\.`}, Webhook: config.AlertWebhook{URL: a.URL}},
		{Name: "b", Topics: []string{`^x\.`, `^y\.`}, Webhook: config.AlertWebhook{URL: b.URL}}, // x. is a's: b owns y. only
		{Name: "c", Topics: []string{`^z\.`}, Webhook: config.AlertWebhook{URL: c.URL}},
	})
	first := offline("x.1")
	r.confirm(first)
	if a.phases() != "partitions_offline:start" || b.phases() != "" || c.phases() != "" {
		t.Fatalf("x.1 is a's: a %q, b %q, c %q", a.phases(), b.phases(), c.phases())
	}
	two := diag.Issue{ID: diag.KindUnderMinISR, Kind: diag.KindUnderMinISR, Severity: diag.Severe, Total: 2,
		Items: []diag.Item{{Name: "y.1", Value: 1}, {Name: "z.1", Value: 1}}}
	r.confirm(first, two)
	if a.phases() != "partitions_offline:start" || b.phases() != "under_min_isr:start" || c.phases() != "under_min_isr:start" {
		t.Errorf("y.1 and z.1: a %q, b %q, c %q", a.phases(), b.phases(), c.phases())
	}
}

// A silence stops the team channels as it stops the global ones.
func TestASilenceHoldsTheTeamsToo(t *testing.T) {
	r := newRig(t)
	team := newHook(t)
	tm := payments
	tm.Webhook.URL = team.URL
	r.e.SetTeams([]config.Team{tm})
	if _, err := r.st.AddSilence(r.ctx, store.Silence{Cluster: "c", Object: diag.KindOffline, Until: r.clk.Now().Add(time.Hour).UnixMilli(), Author: "me"}); err != nil {
		t.Fatal(err)
	}
	r.confirm(offline("payments.in"))
	if g, p := r.phases(), team.phases(); g != "" || p != "" {
		t.Errorf("silenced: global %q, team %q", g, p)
	}
}

// What a team's channel could not take waits in the outbox, and a new engine
// (a restart) sends it once the channel answers; a team that left the
// configuration takes its waiting notifications with it.
func TestTheOutboxOfATeamSurvivesARestart(t *testing.T) {
	r := newRig(t)
	team := newHook(t)
	team.setCode(503)
	tm := payments
	tm.Webhook.URL = team.URL
	r.e.SetTeams([]config.Team{tm})
	r.confirm(offline("payments.in"))
	if p := team.phases(); p != "" {
		t.Fatalf("the channel is down: %q", p)
	}
	if g := r.phases(); g != "partitions_offline:start" {
		t.Fatalf("the global channel is not held by the team's: %q", g)
	}
	team.setCode(200)
	restarted := New(r.cfg, r.st, r.clk, quiet())
	restarted.SetTeams([]config.Team{tm})
	r.clk.Advance(2 * time.Hour) // past the delay of the next try
	restarted.Deliver(r.ctx)
	if p := team.phases(); p != "partitions_offline:start" {
		t.Errorf("after the restart: %q", p)
	}
	if due, _ := r.st.Due(r.ctx, r.clk.Now().Add(48*time.Hour).UnixMilli(), 10); len(due) != 0 {
		t.Errorf("left in the outbox: %+v", due)
	}

	// Another alert waits for a channel that is down, then the team goes away.
	team.setCode(503)
	r.confirm(offline("payments.in", "payments.out"))
	gone := New(r.cfg, r.st, r.clk, quiet())
	r.clk.Advance(2 * time.Hour)
	gone.Deliver(r.ctx)
	if due, _ := r.st.Due(r.ctx, r.clk.Now().Add(48*time.Hour).UnixMilli(), 10); len(due) != 0 {
		t.Errorf("a team that left the configuration keeps %+v", due)
	}
}

func TestTeamMailKeepsTheRelayOfAlertsAndChangesTheRecipients(t *testing.T) {
	r := newRig(t)
	mail := make(chan string, 4)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go serveSMTP(ln, mail)
	r.cfg.Webhook = config.AlertWebhook{}
	r.cfg.Mail = config.AlertMail{Addr: ln.Addr().String(), From: "k@example", To: []string{"oncall@example"}}
	r.e = New(r.cfg, r.st, r.clk, quiet())
	tm := payments
	tm.Mail.To = []string{"payments@example", "lead@example"}
	r.e.SetTeams([]config.Team{tm})
	if got := fmt.Sprint(r.e.Channels()); got != "[mail team:payments:mail]" {
		t.Fatalf("channels: %s", got)
	}
	r.confirm(offline("payments.in"))
	var to []string
	for range 2 {
		select {
		case m := <-mail:
			head, _, _ := strings.Cut(m, "\r\n\r\n")
			for _, line := range strings.Split(head, "\r\n") {
				if v, ok := strings.CutPrefix(line, "To: "); ok {
					to = append(to, v)
				}
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("mails: %v", to)
		}
	}
	slices.Sort(to)
	if !slices.Equal(to, []string{"oncall@example", "payments@example, lead@example"}) {
		t.Errorf("recipients: %q", to)
	}
}

// A team's mail needs the relay: without one, it has no channel.
func TestTeamMailWithoutRelayIsNoChannel(t *testing.T) {
	r := newRig(t)
	tm := payments
	tm.Mail.To = []string{"payments@example"}
	r.e.SetTeams([]config.Team{tm})
	if got := fmt.Sprint(r.e.Channels()); got != "[webhook]" {
		t.Errorf("channels: %s", got)
	}
}

// Without teams, the channels and the routing are what they were.
func TestWithoutTeamsNothingChanges(t *testing.T) {
	r := newRig(t)
	r.e.SetTeams(nil)
	if got := fmt.Sprint(r.e.Channels()); got != "[webhook]" {
		t.Errorf("channels: %s", got)
	}
	r.confirm(offline("payments.in"))
	if g := r.phases(); g != "partitions_offline:start" {
		t.Errorf("global: %q", g)
	}
}
