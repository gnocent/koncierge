package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/auth"
	"koncierge/internal/config"
)

// No secret of a channel leaves, the text of the error of the relay or of the webhook included; the mail channels that
// fail alike name the relay, and the text that waits is given without its link.
func TestOutgoingKeepsTheSecretsAndNamesTheRelay(t *testing.T) {
	ctx := context.Background()
	relay, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { relay.Close() })
	go func() {
		for {
			conn, err := relay.Accept()
			if err != nil {
				return
			}
			fmt.Fprint(conn, "554 SECRETRELAY go away\r\n")
			conn.Close()
		}
	}()
	r := serveRoles(t, localClusters)
	r.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	eng := alerts.New(config.Alerts{
		Webhook: config.AlertWebhook{URL: "http://user:SECRETPASS@127.0.0.1:1/SECRETPATH?token=SECRETQUERY", Headers: map[string]string{"Authorization": "SECRETHEADER"}},
		Mail:    config.AlertMail{Addr: relay.Addr().String(), From: "k@example", To: []string{"oncall@example"}},
	}, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	eng.SetTeams([]config.Team{{Name: "pay", Mail: config.TeamMail{To: []string{"pay@example"}}}})
	r.reg.SetAlerts(eng)
	now := r.clk.Now().UnixMilli()
	for _, ch := range []string{"webhook", "mail", "team:pay:mail"} {
		if _, err := r.st.Meta.ExecContext(ctx, `INSERT INTO alert_outbox(channel, payload, next_at) VALUES (?,?,?)`, ch,
			fmt.Sprintf(`{"cluster":"a","id":"k","kind":"topic_offline","severity":"severe","subject":"orders","phase":"start","since":%d,"link":"https://koncierge.example/c/a"}`, now), now); err != nil {
			t.Fatal(err)
		}
	}
	eng.Deliver(ctx)
	if err := r.st.Audit(ctx, "SECRETACTOR", "alert.test", "mail", map[string]any{"ok": false, "reason": "smtp", "duration_ms": 3}); err != nil {
		t.Fatal(err)
	}

	status, body := r.must("alice", localPassword).do("GET", "/api/v1/messages/outgoing?cluster=a", nil)
	if status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	for _, hidden := range []string{"SECRET", "127.0.0.1", "oncall@", "pay@", "koncierge.example"} {
		if strings.Contains(body, hidden) {
			t.Errorf("%q in %s", hidden, body)
		}
	}
	var got outgoingAnswer
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if g := got.Relay; g == nil || g.Reason != alerts.ReasonSMTP || g.Since != now || strings.Join(g.Channels, " ") != "mail team:pay:mail" {
		t.Errorf("relay: %+v", g)
	}
	if got.Total.Waiting != 3 || got.Total.Sent != 0 || got.Total.Failed != 0 {
		t.Errorf("total: %+v", got.Total)
	}
	for _, c := range got.Channels {
		want := "[severe] a: topic_offline orders" // the webhook says the codes, the mail the clear text and its date
		if c.ID != "webhook" {
			want = "[To handle] a: topic_offline, orders\n\nSince " + time.UnixMilli(now).UTC().Format("02/01 at 15:04 UTC")
		}
		if f := c.Failing; f == nil || (c.ID == "webhook" && f.Text != want) || (c.ID != "webhook" && !strings.HasPrefix(f.Text, want)) || f.Tries != 1 {
			t.Errorf("%s: %+v", c.ID, c.Failing)
		}
	}
}

// Sixty channels and 3 000 sends stay under the 300 KiB the screen is given; the time is said, not judged.
func TestOutgoingWeightAtSixtyChannels(t *testing.T) {
	ctx := context.Background()
	r := serveRoles(t, localClusters)
	r.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	eng := alerts.New(config.Alerts{Mail: config.AlertMail{Addr: "relay.example:25", From: "k@example"}}, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	var teams []config.Team
	for i := range 60 {
		teams = append(teams, config.Team{Name: fmt.Sprintf("team-%02d", i), Mail: config.TeamMail{To: []string{"t@example"}}})
	}
	eng.SetTeams(teams)
	r.reg.SetAlerts(eng)
	now := r.clk.Now()
	for i := range 3000 {
		ch, at := fmt.Sprintf("team:team-%02d:mail", i%60), now.Add(-time.Duration(i%168)*time.Hour).UnixMilli()
		if err := r.st.RecordSent(ctx, ch, "a", at); err != nil {
			t.Fatal(err)
		}
		if _, err := r.st.Meta.ExecContext(ctx, `INSERT INTO alert_episode(id, cluster, alert, kind, severity, subject, opened_ms, closed_ms) VALUES (?,'a',?,'topic_offline','severe',?,?,?)`,
			i+1, fmt.Sprint(i), fmt.Sprintf("orders-by-region-%d", i), at, at+1); err != nil {
			t.Fatal(err)
		}
		if err := r.st.RecordDelivery(ctx, int64(i+1), ch, at, ""); err != nil {
			t.Fatal(err)
		}
	}
	session := r.must("alice", localPassword)
	start := time.Now()
	status, body := session.do("GET", "/api/v1/messages/outgoing", nil)
	t.Logf("%d bytes in %s", len(body), time.Since(start))
	if status != 200 || len(body) > 300<<10 {
		t.Errorf("%d: %d bytes", status, len(body))
	}
}
