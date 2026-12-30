package clusters

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strconv"
	"testing"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/auth"
	"koncierge/internal/config"
)

// An approval given up whose result is unknown says so on the list and on the channel; another does not. An alert given up is
// told apart from one that waits.
func TestOutgoingSaysAnUnknownApprovalAndAnAlertGivenUp(t *testing.T) {
	ctx := context.Background()
	r := serveRoles(t, localClusters)
	r.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	eng := alerts.New(config.Alerts{Webhook: config.AlertWebhook{URL: "http://hooks.example/x"}}, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.reg.SetAlerts(eng)
	now := r.clk.Now().UnixMilli()
	for id, class := range map[int]string{1: "timeout", 2: "timeout"} {
		if _, err := r.st.Meta.ExecContext(ctx, `INSERT INTO alert_episode(id, cluster, alert, kind, severity, subject, opened_ms) VALUES (?,'a',?,'topic_offline','warn','t',?)`,
			id, "k"+strconv.Itoa(id), now-1000); err != nil {
			t.Fatal(err)
		}
		if err := r.st.RecordDelivery(ctx, int64(id), "webhook", now-500, class); err != nil {
			t.Fatal(err)
		}
	}
	// Episode 1 waits for a new try, episode 2 is given up.
	if _, err := r.st.Meta.ExecContext(ctx, `INSERT INTO alert_outbox(channel, payload, next_at, tries, fail_class, fail_ms) VALUES ('webhook','{"cluster":"a","id":"k1","episode":1}',?,3,'timeout',?)`, now+60, now-500); err != nil {
		t.Fatal(err)
	}
	audit := func(target string, d map[string]any) {
		t.Helper()
		r.clk.Advance(time.Second)
		if err := r.st.Audit(ctx, "system", "alert.failed", target, d); err != nil {
			t.Fatal(err)
		}
	}
	audit("a/approval:3", map[string]any{"channel": "webhook", "reason": "status", "tries": 1, "lost": "approval", "title": "t",
		"approval": map[string]any{"id": 3, "state": "failed", "kind": "topic.delete", "target": "orders", "unknown": true}})
	audit("a/approval:4", map[string]any{"channel": "webhook", "reason": "status", "tries": 1, "lost": "approval", "title": "t",
		"approval": map[string]any{"id": 4, "state": "failed", "kind": "topic.delete", "target": "orders"}})
	status, body := r.must("alice", localPassword).do("GET", "/api/v1/messages/outgoing", nil)
	if status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	var got struct {
		Alerts []struct {
			ID      int64
			GivenUp bool `json:"given_up"`
		}
		Messages []struct{ Approval map[string]any }
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil || len(got.Messages) != 2 || len(got.Alerts) != 2 {
		t.Fatalf("%v %s", err, body)
	}
	if _, has := got.Messages[0].Approval["unknown"]; has {
		t.Errorf("the last one is known: %s", body)
	}
	if u, has := got.Messages[1].Approval["unknown"]; !has || u != true {
		t.Errorf("the first one is unknown: %s", body)
	}
	for _, a := range got.Alerts {
		if a.GivenUp != (a.ID == 2) {
			t.Errorf("alert %d given_up %v: %s", a.ID, a.GivenUp, body)
		}
	}
}
