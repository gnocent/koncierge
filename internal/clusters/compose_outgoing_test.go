package clusters

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/auth"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

// Each kind of reader has the channels, the counts and the messages of what they read, and nothing says the rest.
func TestOutgoingRouteByKindOfReader(t *testing.T) {
	ctx := context.Background()
	r := serveRoles(t, strings.Replace(localClusters, "mode: local", "mode: local\n  super_admins: [root]", 1))
	r.addLocal("lea", auth.RoleReader, nil)
	r.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator, "b": auth.RoleReader})
	r.addLocal("dora", auth.RoleOperator, map[string]auth.Role{"b": auth.RoleReader, "c": auth.RoleNone})
	r.addLocal("root", auth.RoleReader, nil)
	eng := alerts.New(config.Alerts{
		Webhook: config.AlertWebhook{URL: "http://hooks.example/SECRETPATH?token=SECRETQUERY", Headers: map[string]string{"Authorization": "SECRETHEADER"}},
		Mail:    config.AlertMail{Addr: "relay.example:25", From: "k@example", To: []string{"oncall@example", "second@example"}},
	}, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	eng.SetTeams([]config.Team{{Name: "pay", Mail: config.TeamMail{To: []string{"pay@example"}}}})
	r.reg.SetAlerts(eng)

	now := r.clk.Now().UnixMilli()
	hour := store.HourStart(now)
	for cluster, n := range map[string]int{"a": 2, "b": 3, "c": 5} {
		for range n {
			if err := r.st.RecordSent(ctx, "webhook", cluster, now); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := r.st.RecordSent(ctx, "old-hook", "a", now-2*dayMS); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct{ author, subject, clusters, state string }{
		{"x", "on a", `["a"]`, store.MessageDelivered}, {"x", "on c", `["c"]`, store.MessageDelivered},
		{"alice", "free", `[]`, store.MessageFailed}, {"x", "free of x", `[]`, store.MessageDelivered},
	} {
		m, err := r.st.BeginMessageSent(ctx, store.MessageSent{Author: x.author, Subject: x.subject, Text: "BODY", Pieces: "[]", Channels: `["team:pay:mail"]`,
			Recipients: `["pay@example"]`, Clusters: x.clusters})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.st.FinishMessageSent(ctx, m.ID, x.state, "", "", "", 0); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.st.Meta.ExecContext(ctx, `INSERT INTO alert_outbox(channel, payload, next_at, held) VALUES ('webhook','{"cluster":"a"}',1,1), ('webhook','{"cluster":"c"}',1,1)`); err != nil {
		t.Fatal(err)
	}

	type answer struct {
		Channels []struct {
			ID, Kind, Team        string
			Addresses, Sent, Held int
			Gone                  bool
			Last                  int64
			Days                  [][2]int64
		}
		Mails        []map[string]any
		Reserved     bool
		CountedSince int64 `json:"counted_since"`
	}
	// figures are "channel sent/held" and the subjects of the messages.
	figures := func(who, body string) (string, string) {
		t.Helper()
		var got answer
		if err := json.Unmarshal([]byte(body), &got); err != nil {
			t.Fatalf("%s: %v %s", who, err, body)
		}
		var chans, subjects []string
		for _, c := range got.Channels {
			chans = append(chans, c.ID+" "+strconv.Itoa(c.Sent)+"/"+strconv.Itoa(c.Held))
		}
		for _, m := range got.Mails {
			subjects = append(subjects, m["subject"].(string))
			if m["text"] != nil {
				t.Errorf("%s: the text of a message is given", who)
			}
		}
		slices.Sort(subjects)
		for _, hidden := range []string{"SECRET", "hooks.example", "BODY", "oncall@", "second@"} {
			if strings.Contains(body, hidden) {
				t.Errorf("%s: %q in %s", who, hidden, body)
			}
		}
		return strings.Join(chans, ", "), strings.Join(subjects, ", ")
	}
	ask := func(name, query string) (int, string) {
		t.Helper()
		return r.must(name, localPassword).do("GET", "/api/v1/messages/outgoing"+query, nil)
	}
	for _, c := range []struct {
		who, channels, mails string
		reserved             bool
	}{
		{"lea", "", "", true},
		{"alice", "team:pay:mail 1/0, webhook 2/1, old-hook 1/0, mail 0/0", "free, on a", false},
		{"dora", "webhook 2/1, old-hook 1/0, team:pay:mail 1/0, mail 0/0", "on a", false},
		{"root", "team:pay:mail 1/0", "free, free of x", false},
	} {
		status, body := ask(c.who, "")
		if status != 200 {
			t.Fatalf("%s: %d %s", c.who, status, body)
		}
		var got answer
		json.Unmarshal([]byte(body), &got)
		if ch, mails := figures(c.who, body); ch != c.channels || mails != c.mails || got.Reserved != c.reserved {
			t.Errorf("%s: %q %q reserved %v", c.who, ch, mails, got.Reserved)
		}
		if c.who != "alice" {
			continue
		}
		w := got.Channels[1]
		if w.Kind != "webhook" || w.Addresses != 0 || w.Gone || w.Last != hour || len(w.Days) != 1 || w.Days[0] != [2]int64{now - now%dayMS, 2} {
			t.Errorf("webhook: %+v (hour %d)", w, hour)
		}
		if old, team, mail := got.Channels[2], got.Channels[0], got.Channels[3]; !old.Gone || team.Team != "pay" || team.Kind != "mail" || team.Addresses != 1 ||
			team.Last != now || mail.Addresses != 2 || mail.Days == nil || got.CountedSince == 0 {
			t.Errorf("channels: %+v", got)
		}
	}
	// A tool speaks for a super administrator without what makes him super.
	asked := auth.User{Name: "root", Role: auth.RoleReader}
	status, raw, err := r.server.Call(ctx, asked, "GET", "/api/v1/messages/outgoing", nil)
	if err != nil || status != 200 {
		t.Fatalf("call: %d %v", status, err)
	}
	body := string(raw)
	if ch, mails := figures("tool", body); ch != "" || mails != "" || !strings.Contains(body, `"reserved":true`) {
		t.Errorf("tool: %s", body)
	}

	// The days are those of the viewer, the period is bounded, and what is counted does not reach past what is kept.
	_, body = ask("alice", "?tz=840")
	var shifted answer
	json.Unmarshal([]byte(body), &shifted)
	if local := now + 840*60_000; shifted.Channels[1].Days[0][0] != local-local%dayMS-840*60_000 {
		t.Errorf("days of the viewer: %+v", shifted.Channels[0].Days)
	}
	for _, q := range []string{"?from=x", "?from=2&to=1", "?from=1", "?tz=900"} {
		if status, _ := ask("alice", q); status != 400 {
			t.Errorf("%s: %d", q, status)
		}
	}
	r.clk.Advance(400 * 24 * time.Hour)
	_, body = ask("alice", "")
	var later answer
	json.Unmarshal([]byte(body), &later)
	if want := r.clk.Now().Add(-outgoingKept).UnixMilli(); later.CountedSince != want {
		t.Errorf("counted since %d, want %d", later.CountedSince, want)
	}
}

// A channel is in the worst state that is true of it: an alert tried again, one given up, a message refused alone, a
// cap that keeps lines (no failure), a channel no longer set; a cluster the caller does not operate counts for nothing.
func TestOutgoingStates(t *testing.T) {
	ctx := context.Background()
	r := serveRoles(t, localClusters)
	r.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator, "c": auth.RoleReader})
	eng := alerts.New(config.Alerts{
		Webhook: config.AlertWebhook{URL: "http://hooks.example/x"},
		Mail:    config.AlertMail{Addr: "relay.example:25", From: "k@example", To: []string{"oncall@example"}},
	}, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	eng.SetTeams([]config.Team{{Name: "pay", Mail: config.TeamMail{To: []string{"pay@example"}}}, {Name: "ops", Mail: config.TeamMail{To: []string{"ops@example"}}}})
	r.reg.SetAlerts(eng)
	now := r.clk.Now().UnixMilli()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := r.st.Meta.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	for id, cluster := range []string{"a", "a", "a", "c"} {
		exec(`INSERT INTO alert_episode(id, cluster, alert, kind, severity, subject, opened_ms) VALUES (?,?,?,'topic_offline','severe',?,?)`,
			id+1, cluster, "k"+strconv.Itoa(id+1), "t"+strconv.Itoa(id+1), now-1000)
	}
	// Episode 1 waits for a new try on the webhook, 2 was given up on the mail, 3 is kept by the cap, 4 is hidden.
	for _, x := range []struct {
		episode int
		channel string
		class   string
	}{{1, "webhook", "timeout"}, {2, "mail", "smtp"}, {4, "team:ops:mail", "dns"}} {
		if err := r.st.RecordDelivery(ctx, int64(x.episode), x.channel, now-500, x.class); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO alert_outbox(channel, payload, next_at, held, tries, fail_class, fail_ms) VALUES
		('webhook','{"cluster":"a","id":"k1","episode":1}',?,0,3,'timeout',?),
		('webhook','{"cluster":"a","id":"k2","episode":2}',?,0,0,'',0),
		('old-hook','{"cluster":"a","id":"k3","episode":3}',?,1,0,'',0),
		('team:ops:mail','{"cluster":"c","id":"k4","episode":4}',?,0,7,'dns',?)`, now+60, now-500, now, now+60, now, now)
	m, err := r.st.BeginMessageSent(ctx, store.MessageSent{Author: "x", Subject: "s", Text: "BODY", Pieces: "[]", Channels: `["team:pay:mail"]`, Recipients: `[]`, Clusters: `["a"]`})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.st.FinishMessageSent(ctx, m.ID, store.MessageFailed, "smtp", "", "", 0); err != nil {
		t.Fatal(err)
	}

	status, body := r.must("alice", localPassword).do("GET", "/api/v1/messages/outgoing", nil)
	if status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	var got outgoingAnswer
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	var chans []string
	for _, c := range got.Channels {
		line := c.ID + " " + c.State + " " + strconv.Itoa(c.Waiting) + "/" + strconv.Itoa(c.Held)
		if f := c.Failing; f != nil {
			line += " " + f.Reason + " " + strconv.Itoa(f.Tries) + " " + strconv.FormatBool(f.Next > 0) + " " + f.Alert.Title
		}
		if c.Gone {
			line += " gone"
		}
		chans = append(chans, line)
	}
	if want := []string{
		"webhook failing 2/0 timeout 3 true topic_offline t1",
		"mail given_up 0/0 smtp 0 false topic_offline t2",
		"team:pay:mail mail_failed 0/0",
		"old-hook ok 0/1 gone",
		"team:ops:mail ok 0/0",
	}; !slices.Equal(chans, want) {
		t.Errorf("channels:\n%s", strings.Join(chans, "\n"))
	}
	var lines []string
	for _, a := range got.Alerts {
		lines = append(lines, strconv.FormatInt(a.ID, 10)+" "+a.Channel+" "+a.Error+" "+strconv.Itoa(a.Sent))
	}
	slices.Sort(lines)
	if want := []string{"1 webhook timeout 0", "2 mail smtp 0", "3 old-hook  0"}; !slices.Equal(lines, want) || got.Partial {
		t.Errorf("alerts: %q", lines)
	}
}

// What a channel counts is counted before the list is cut, and what waits is kept apart from what was given up.
func TestOutgoingCountsBeforeTheCut(t *testing.T) {
	ctx := context.Background()
	r := serveRoles(t, localClusters)
	r.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	eng := alerts.New(config.Alerts{Webhook: config.AlertWebhook{URL: "http://hooks.example/x"},
		Mail: config.AlertMail{Addr: "relay.example:25", From: "k@example", To: []string{"oncall@example"}}}, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.reg.SetAlerts(eng)
	now := r.clk.Now().UnixMilli()
	// Episode 1 is severe and waits, 2 is a warning given up, the others arrived.
	for id := 1; id <= outgoingAlertsMax+1; id++ {
		severity, class := "info", ""
		switch id {
		case 1:
			severity, class = "severe", "timeout"
		case 2:
			severity, class = "warn", "timeout"
		}
		if _, err := r.st.Meta.ExecContext(ctx, `INSERT INTO alert_episode(id, cluster, alert, kind, severity, subject, opened_ms) VALUES (?,'a',?,'topic_offline',?,?,?)`,
			id, "k"+strconv.Itoa(id), severity, "t", now-1000); err != nil {
			t.Fatal(err)
		}
		if err := r.st.RecordDelivery(ctx, int64(id), "webhook", now-500, class); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.st.Meta.ExecContext(ctx, `INSERT INTO alert_outbox(channel, payload, next_at, tries, fail_class, fail_ms) VALUES ('webhook','{"cluster":"a","id":"k1","episode":1}',?,3,'timeout',?)`, now+60, now-500); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{store.MessageFailed, store.MessageFailed, store.MessageUnknown} {
		m, err := r.st.BeginMessageSent(ctx, store.MessageSent{Author: "x", Subject: "s", Text: "BODY", Pieces: "[]", Channels: `["mail"]`, Recipients: `[]`, Clusters: `["a"]`})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.st.FinishMessageSent(ctx, m.ID, state, "smtp", "", "", 0); err != nil {
			t.Fatal(err)
		}
	}

	status, body := r.must("alice", localPassword).do("GET", "/api/v1/messages/outgoing", nil)
	if status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	var got struct {
		Alerts   []any
		Partial  bool
		Channels []struct {
			ID     string
			Alerts struct {
				Severe, Warn, Info int
			}
			Undelivered struct {
				Waiting int
				GivenUp int `json:"given_up"`
			}
			Refused, Unsure int
		}
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, c := range got.Channels {
		lines = append(lines, fmt.Sprintf("%s %v %v %d %d", c.ID, c.Alerts, c.Undelivered, c.Refused, c.Unsure))
	}
	if want := []string{"webhook {1 1 199} {1 1} 0 0", "mail {0 0 0} {0 0} 2 1"}; !slices.Equal(lines, want) || !got.Partial || len(got.Alerts) != outgoingAlertsMax {
		t.Errorf("channels: %q, %d alerts, partial %v", lines, len(got.Alerts), got.Partial)
	}
}

// The alerts are counted once each, the share of the cluster of the screen apart, and the answer says how much of
// the estate it speaks of: all, a part, or nothing.
func TestOutgoingSaysItsScope(t *testing.T) {
	ctx := context.Background()
	r := serveRoles(t, localClusters)
	r.addLocal("olga", auth.RoleOperator, nil)
	r.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator, "b": auth.RoleReader})
	r.addLocal("lea", auth.RoleReader, nil)
	now := r.clk.Now().UnixMilli()
	for id, x := range []struct{ cluster, severity string }{{"a", "severe"}, {"b", "severe"}, {"b", "info"}} {
		if _, err := r.st.Meta.ExecContext(ctx, `INSERT INTO alert_episode(id, cluster, alert, kind, severity, subject, opened_ms) VALUES (?,?,?,'topic_offline',?,'t',?)`,
			id+1, x.cluster, "k"+strconv.Itoa(id+1), x.severity, now-1000); err != nil {
			t.Fatal(err)
		}
		// Two channels for one alert: it rings once.
		for _, ch := range []string{"webhook", "mail"} {
			if err := r.st.RecordDelivery(ctx, int64(id+1), ch, now-500, ""); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, c := range []struct{ who, query, rung, scope string }{
		{"olga", "", `{"severe":{"n":2},"warn":{"n":0},"info":{"n":1}}`, `{"clusters":3,"all":true}`},
		{"olga", "?cluster=a", `{"severe":{"n":2,"here":1},"warn":{"n":0,"here":0},"info":{"n":1,"here":0}}`, `{"clusters":3,"all":true}`},
		{"alice", "?cluster=a", `{"severe":{"n":1,"here":1},"warn":{"n":0,"here":0},"info":{"n":0,"here":0}}`, `{"clusters":1,"all":false}`},
		{"alice", "?cluster=b", `{"severe":{"n":1},"warn":{"n":0},"info":{"n":0}}`, `{"clusters":1,"all":false}`},
		{"lea", "?cluster=a", `{"severe":{"n":0},"warn":{"n":0},"info":{"n":0}}`, `{"clusters":0,"all":false}`},
		{"lea", "?cluster=%00", `{"severe":{"n":0},"warn":{"n":0},"info":{"n":0}}`, `{"clusters":0,"all":false}`},
	} {
		status, body := r.must(c.who, localPassword).do("GET", "/api/v1/messages/outgoing"+c.query, nil)
		var got struct{ Rung, Scope json.RawMessage }
		if err := json.Unmarshal([]byte(body), &got); err != nil || status != 200 {
			t.Fatalf("%s: %d %s", c.who, status, body)
		}
		if string(got.Rung) != c.rung || string(got.Scope) != c.scope {
			t.Errorf("%s%s: %s %s", c.who, c.query, got.Rung, got.Scope)
		}
	}
}

// A channel says its last trial of the last 30 days, from the audit trail, to who operates a cluster; never its author.
func TestOutgoingSaysTheLastTrial(t *testing.T) {
	ctx := context.Background()
	r := serveRoles(t, localClusters)
	r.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	r.addLocal("lea", auth.RoleReader, nil)
	eng := alerts.New(config.Alerts{Webhook: config.AlertWebhook{URL: "http://hooks.example/SECRETPATH"},
		Mail: config.AlertMail{Addr: "relay.example:25", From: "k@example", To: []string{"oncall@example"}}}, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	eng.SetTeams([]config.Team{{Name: "pay", Mail: config.TeamMail{To: []string{"pay@example"}}}})
	r.reg.SetAlerts(eng)
	try := func(channel string, ok bool, reason string, ms int) {
		t.Helper()
		if err := r.st.Audit(ctx, "SECRETACTOR", "alert.test", channel, map[string]any{"ok": ok, "reason": reason, "duration_ms": ms}); err != nil {
			t.Fatal(err)
		}
	}
	try("mail", true, "", 5)
	r.clk.Advance(31 * 24 * time.Hour)
	try("webhook", true, "", 7)
	r.clk.Advance(time.Minute)
	try("webhook", false, "timeout", 10000)
	now := r.clk.Now().UnixMilli()
	// A message that lea reads names the webhook: she has the channel, not its trials.
	m, err := r.st.BeginMessageSent(ctx, store.MessageSent{Author: "lea", Subject: "s", Text: "BODY", Pieces: "[]", Channels: `["webhook"]`, Recipients: `[]`, Clusters: `["removed"]`})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.st.FinishMessageSent(ctx, m.ID, store.MessageDelivered, "", "", "", 0); err != nil {
		t.Fatal(err)
	}
	for who, want := range map[string]string{
		"alice": fmt.Sprintf(`mail - | team:pay:mail - | webhook {"at":%d,"ok":false,"reason":"timeout","duration_ms":10000}`, now),
		"lea":   "webhook -",
	} {
		status, body := r.must(who, localPassword).do("GET", "/api/v1/messages/outgoing", nil)
		var got struct {
			Channels []struct {
				ID        string
				LastTrial json.RawMessage `json:"last_trial"`
			}
		}
		if err := json.Unmarshal([]byte(body), &got); err != nil || status != 200 {
			t.Fatalf("%s: %d %s", who, status, body)
		}
		var lines []string
		for _, c := range got.Channels {
			lines = append(lines, c.ID+" "+cmp.Or(string(c.LastTrial), "-"))
		}
		slices.Sort(lines)
		if strings.Join(lines, " | ") != want || strings.Contains(body, "SECRET") {
			t.Errorf("%s: %s", who, body)
		}
	}
}
