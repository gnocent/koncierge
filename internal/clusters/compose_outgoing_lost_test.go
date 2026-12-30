package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/auth"
	"koncierge/internal/config"
)

// A message given up that is no alert (an approval, an event) is counted and listed, for the clusters the caller
// operates only; a first failure that is tried again is not in it (the audit trail does not say it lost anything).
func TestOutgoingCountsTheMessagesGivenUp(t *testing.T) {
	ctx := context.Background()
	r := serveRoles(t, localClusters)
	r.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator, "c": auth.RoleReader})
	r.addLocal("lea", auth.RoleReader, nil)
	eng := alerts.New(config.Alerts{Webhook: config.AlertWebhook{URL: "http://hooks.example/x"}}, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.reg.SetAlerts(eng)
	audit := func(target string, d map[string]any) {
		t.Helper()
		r.clk.Advance(time.Second)
		if err := r.st.Audit(ctx, "system", "alert.failed", target, d); err != nil {
			t.Fatal(err)
		}
	}
	audit("a/approval:1", map[string]any{"channel": "webhook", "reason": "status", "tries": 1, "lost": "approval", "title": "Refused by bob: topic.delete orders (requested by ann)"})
	audit("a/event:2", map[string]any{"channel": "webhook", "reason": "timeout", "tries": 8, "lost": "event", "title": "topic orders created"})
	audit("a/approval:3", map[string]any{"channel": "webhook", "reason": "timeout", "tries": 1}) // tried again: lost nothing
	audit("c/approval:4", map[string]any{"channel": "webhook", "reason": "status", "tries": 1, "lost": "approval", "title": "hidden"})

	type answer struct {
		Channels []struct {
			ID      string
			State   string
			Lost    int
			Failing *struct {
				Reason  string
				Message *struct{ Cluster, Kind, Title string }
			}
		}
		Messages        []outgoingMessage
		MessagesPartial bool `json:"messages_partial"`
		Total           struct{ Failed int }
	}
	read := func(who string) answer {
		t.Helper()
		status, body := r.must(who, localPassword).do("GET", "/api/v1/messages/outgoing", nil)
		if status != 200 {
			t.Fatalf("%s: %d %s", who, status, body)
		}
		var got answer
		if err := json.Unmarshal([]byte(body), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := read("alice")
	if len(got.Messages) != 2 || got.Messages[0].Kind != "event" || got.Messages[1].Kind != "approval" || got.Messages[1].Error != "status" ||
		got.Messages[1].Cluster != "a" || got.Messages[1].Channel != "webhook" || got.Messages[0].Tries != 8 || got.Total.Failed != 2 || got.MessagesPartial {
		t.Errorf("messages: %+v failed %d", got.Messages, got.Total.Failed)
	}
	w := got.Channels[0]
	if w.ID != "webhook" || w.Lost != 2 || w.State != "given_up" || w.Failing == nil || w.Failing.Message == nil || w.Failing.Message.Kind != "event" || w.Failing.Reason != "timeout" {
		t.Errorf("channel: %+v", w)
	}
	if lea := read("lea"); len(lea.Messages) != 0 || lea.Total.Failed != 0 {
		t.Errorf("a reader without the operator role sees %+v", lea)
	}
}

// 201 given up: 200 lines and the 201 counted.
func TestOutgoingCutsTheMessagesGivenUpAndCountsThemAll(t *testing.T) {
	ctx := context.Background()
	r := serveRoles(t, localClusters)
	r.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	eng := alerts.New(config.Alerts{Webhook: config.AlertWebhook{URL: "http://hooks.example/x"}}, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.reg.SetAlerts(eng)
	for i := range 201 {
		if err := r.st.Audit(ctx, "system", "alert.failed", fmt.Sprintf("a/approval:%d", i), map[string]any{"channel": "webhook", "reason": "status", "tries": 1, "lost": "approval", "title": "t"}); err != nil {
			t.Fatal(err)
		}
	}
	status, body := r.must("alice", localPassword).do("GET", "/api/v1/messages/outgoing", nil)
	if status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	var got struct {
		Channels        []struct{ Lost int }
		Messages        []any
		MessagesPartial bool `json:"messages_partial"`
		Total           struct{ Failed int }
	}
	json.Unmarshal([]byte(body), &got)
	if len(got.Messages) != 200 || !got.MessagesPartial || got.Channels[0].Lost != 201 || got.Total.Failed != 201 {
		t.Errorf("%d lines, partial %v, lost %d, failed %d", len(got.Messages), got.MessagesPartial, got.Channels[0].Lost, got.Total.Failed)
	}
}

// The request of an approval given up reaches the list and the channel; an event, and an abandon written before it was kept, carry none.
func TestOutgoingNamesTheRequestOfAnApprovalGivenUp(t *testing.T) {
	ctx := context.Background()
	r := serveRoles(t, localClusters)
	r.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	eng := alerts.New(config.Alerts{Webhook: config.AlertWebhook{URL: "http://hooks.example/x"}}, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.reg.SetAlerts(eng)
	audit := func(target string, d map[string]any) {
		t.Helper()
		r.clk.Advance(time.Second)
		if err := r.st.Audit(ctx, "system", "alert.failed", target, d); err != nil {
			t.Fatal(err)
		}
	}
	audit("a/approval:1", map[string]any{"channel": "webhook", "reason": "status", "tries": 1, "lost": "approval", "title": "old"})
	audit("a/event:2", map[string]any{"channel": "webhook", "reason": "status", "tries": 1, "lost": "event", "title": "topic created"})
	audit("a/approval:3", map[string]any{"channel": "webhook", "reason": "status", "tries": 1, "lost": "approval", "title": "Refused by bob: topic.delete orders",
		"approval": map[string]any{"id": 3, "state": "refused", "kind": "topic.delete", "target": "orders"}})
	status, body := r.must("alice", localPassword).do("GET", "/api/v1/messages/outgoing", nil)
	if status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	var got struct {
		Messages []struct {
			Kind     string
			Approval *struct {
				ID                  int64
				State, Kind, Target string
			}
		}
		Channels []struct {
			Failing *struct {
				Message *struct{ Approval *struct{ ID int64 } }
			}
		}
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil || len(got.Messages) != 3 {
		t.Fatalf("%v %s", err, body)
	}
	if a := got.Messages[0].Approval; a == nil || a.ID != 3 || a.State != "refused" || a.Kind != "topic.delete" || a.Target != "orders" {
		t.Errorf("approval of the last: %+v", a)
	}
	if got.Messages[1].Approval != nil || got.Messages[2].Approval != nil {
		t.Errorf("an event and an old abandon name no request: %+v", got.Messages)
	}
	if f := got.Channels[0].Failing; f == nil || f.Message == nil || f.Message.Approval == nil || f.Message.Approval.ID != 3 {
		t.Errorf("the channel speaks with the last one: %s", body)
	}
}

// The message given up that is the latest speaks for the channel, whatever gave up before it: an alert, then an approval, comes
// out as the approval; an approval, then an alert, stays the alert. A send of the same hour, minutes later, is the last send.
func TestOutgoingTheLatestAbandonSpeaksForTheChannel(t *testing.T) {
	ctx := context.Background()
	r := serveRoles(t, localClusters)
	r.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	eng := alerts.New(config.Alerts{Webhook: config.AlertWebhook{URL: "http://hooks.example/x"},
		Mail: config.AlertMail{Addr: "relay.example:25", From: "k@example", To: []string{"oncall@example"}}}, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.reg.SetAlerts(eng)
	now := r.clk.Now().UnixMilli()
	for id := 1; id <= 2; id++ {
		if _, err := r.st.Meta.ExecContext(ctx, `INSERT INTO alert_episode(id, cluster, alert, kind, severity, subject, opened_ms) VALUES (?,?,?,'topic_offline','severe',?,?)`,
			id, "a", fmt.Sprint("k", id), fmt.Sprint("t", id), now-1000); err != nil {
			t.Fatal(err)
		}
	}
	lost := func(target, ch string) int64 {
		t.Helper()
		r.clk.Advance(time.Minute)
		if err := r.st.Audit(ctx, "system", "alert.failed", target, map[string]any{"channel": ch, "reason": "status", "tries": 1, "lost": "approval", "title": "Refused"}); err != nil {
			t.Fatal(err)
		}
		return r.clk.Now().UnixMilli()
	}
	// webhook: the alert gave up at now+30 s, the approval at now+1 min.
	if err := r.st.RecordDelivery(ctx, 1, "webhook", now+30_000, "timeout"); err != nil {
		t.Fatal(err)
	}
	approval := lost("a/approval:1", "webhook")
	// mail: the approval first, the alert after it.
	mailApproval := lost("a/approval:2", "mail")
	mailAlert := mailApproval + 60_000
	if err := r.st.RecordDelivery(ctx, 2, "mail", mailAlert, "smtp"); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(5 * time.Minute)
	// The send that follows leaves in the same hour as the approval.
	sent := r.clk.Now().UnixMilli()
	if err := r.st.RecordSent(ctx, "webhook", "a", sent); err != nil {
		t.Fatal(err)
	}
	status, body := r.must("alice", localPassword).do("GET", "/api/v1/messages/outgoing", nil)
	if status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	var got struct {
		Channels []struct {
			ID      string
			Last    int64
			Failing *struct {
				Since   int64
				Message *struct{ Kind string }
				Alert   *struct{ ID int64 }
			}
		}
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	for _, c := range got.Channels {
		switch c.ID {
		case "webhook":
			if c.Failing == nil || c.Failing.Since != approval || c.Failing.Message == nil || c.Failing.Alert != nil {
				t.Errorf("webhook: %+v", c.Failing)
			}
			if c.Last != sent {
				t.Errorf("webhook last %d, want the send at %d", c.Last, sent)
			}
		case "mail":
			if c.Failing == nil || c.Failing.Since != mailAlert || c.Failing.Alert == nil || c.Failing.Message != nil {
				t.Errorf("mail: %+v", c.Failing)
			}
		}
	}
}
