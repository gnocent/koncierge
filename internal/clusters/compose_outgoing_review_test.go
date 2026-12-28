package clusters

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"testing"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/auth"
	"koncierge/internal/config"
	"koncierge/internal/rules"
	"koncierge/internal/store"
)

func outgoingRig(t *testing.T) *rolesRig {
	t.Helper()
	r := serveRoles(t, localClusters)
	r.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	eng := alerts.New(config.Alerts{MinDuration: 2 * time.Minute, Webhook: config.AlertWebhook{URL: "http://hooks.example/x"},
		Mail: config.AlertMail{Addr: "relay.example:25", From: "k@example", To: []string{"oncall@example"}}}, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	teams := []config.Team{{Name: "pay", Mail: config.TeamMail{To: []string{"pay@example"}}}, {Name: "web"}}
	eng.SetTeams(teams)
	r.reg.SetTeams(teams)
	r.reg.SetAlerts(eng)
	return r
}

type outgoingSeen struct {
	Relay *outgoingRelay
	Total struct {
		AlertsWaiting int `json:"alerts_waiting"`
	}
	Channels []struct {
		ID        string
		LastTitle string `json:"last_title"`
	}
}

func outgoingOf(t *testing.T, r *rolesRig) outgoingSeen {
	t.Helper()
	status, body := r.must("alice", localPassword).do("GET", "/api/v1/messages/outgoing", nil)
	var got outgoingSeen
	if err := json.Unmarshal([]byte(body), &got); err != nil || status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	return got
}

// The relay is down only while no mail left since it failed, and a message changed before it left is no failure of it.
func TestOutgoingRelayIsDownOnlyWhileNothingLeaves(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name, reason string
		sent         bool
		relay        bool
	}{{"down", "smtp", false, true}, {"a mail left since", "smtp", true, false}, {"changed", "changed", false, false}} {
		r := outgoingRig(t)
		m, err := r.st.BeginMessageSent(ctx, store.MessageSent{Author: "x", Subject: "s", Text: "b", Pieces: "[]", Channels: `["mail","team:pay:mail"]`, Recipients: `[]`, Clusters: `["a"]`})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.st.FinishMessageSent(ctx, m.ID, store.MessageFailed, c.reason, "", "", 0); err != nil {
			t.Fatal(err)
		}
		r.clk.Advance(time.Minute)
		if c.sent {
			if err := r.st.RecordSent(ctx, "mail", "a", r.clk.Now().UnixMilli()); err != nil {
				t.Fatal(err)
			}
		}
		if got := outgoingOf(t, r); (got.Relay != nil) != c.relay {
			t.Errorf("%s: relay %+v", c.name, got.Relay)
		}
	}
}

// An alert that waits on two channels waits once; a channel says the last title it received, cut from the list or not.
func TestOutgoingCountsDistinctAndKeepsTheLastTitle(t *testing.T) {
	ctx := context.Background()
	r := outgoingRig(t)
	now := r.clk.Now().UnixMilli()
	for id := 1; id <= outgoingAlertsMax+2; id++ {
		if _, err := r.st.Meta.ExecContext(ctx, `INSERT INTO alert_episode(id, cluster, alert, kind, severity, subject, opened_ms) VALUES (?,'a',?,'topic_offline','info',?,?)`,
			id, "k"+strconv.Itoa(id), "t"+strconv.Itoa(id), now-1000); err != nil {
			t.Fatal(err)
		}
		channel, class := "webhook", "timeout"
		if id == outgoingAlertsMax+2 {
			channel, class = "mail", ""
		}
		if err := r.st.RecordDelivery(ctx, int64(id), channel, now-500, class); err != nil {
			t.Fatal(err)
		}
	}
	for _, ch := range []string{"webhook", "team:pay:mail"} {
		if _, err := r.st.Meta.ExecContext(ctx, `INSERT INTO alert_outbox(channel, payload, next_at, tries, fail_class, fail_ms) VALUES (?,'{"cluster":"a","id":"k1","episode":1}',?,3,'timeout',?)`, ch, now+60, now-500); err != nil {
			t.Fatal(err)
		}
	}
	got := outgoingOf(t, r)
	if got.Total.AlertsWaiting != 1 {
		t.Errorf("alerts waiting: %+v", got.Total)
	}
	title := ""
	for _, c := range got.Channels {
		if c.ID == "mail" {
			title = c.LastTitle
		}
	}
	if !strings.Contains(title, "t"+strconv.Itoa(outgoingAlertsMax+2)) {
		t.Errorf("last title %q", title)
	}
}

// The worst delay is that of the longest rule followed, when it holds longer than the minimal duration, and names it.
func TestAlertsWorstDelayCountsTheLongestRule(t *testing.T) {
	r := outgoingRig(t)
	v := 0.5
	if err := r.reg.SetRules([]rules.Spec{{Name: "disks-full", Metric: "broker.fd_used_ratio", Op: ">", Value: &v, For: 10 * time.Minute}}); err != nil {
		t.Fatal(err)
	}
	status, body := r.must("alice", localPassword).do("GET", "/api/v1/alerts?cluster=a", nil)
	if want := `"delay":{"hold_ms":600000,"watch_ms":30000,"send_ms":5000,"rule":"disks-full"}`; status != 200 || !strings.Contains(body, want) {
		t.Errorf("%d %s", status, body)
	}
}

// The teams and whether they have a channel come with the alerts of a cluster, with what the collection counts.
func TestAlertsSayTheTeamsAndTheirChannels(t *testing.T) {
	r := outgoingRig(t)
	status, body := r.must("alice", localPassword).do("GET", "/api/v1/alerts?cluster=a", nil)
	if want := `"teams":[{"name":"pay","topics":0,"groups":0,"channels":["mail"]},{"name":"web","topics":0,"groups":0}]`; status != 200 || !strings.Contains(body, want) {
		t.Errorf("%d %s", status, body)
	}
}
