package clusters

import (
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"

	"koncierge/internal/alerts"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

// outgoing reads what waits in the outbox of the alerts, oldest first.
func outgoing(t *testing.T, r *approvalRig) []alerts.Notification {
	t.Helper()
	rows, err := r.st.Meta.QueryContext(t.Context(), `SELECT channel, payload FROM alert_outbox ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []alerts.Notification
	for rows.Next() {
		var ch, payload string
		if err := rows.Scan(&ch, &payload); err != nil {
			t.Fatal(err)
		}
		var n alerts.Notification
		if err := json.Unmarshal([]byte(payload), &n); err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	return out
}

// A request, then its refusal: two messages on the channels of the alerts. A withdrawal says nothing.
func TestApprovalIsToldAtItsAskingAndItsDecision(t *testing.T) {
	r := newApprovalRig(t)
	eng := alerts.New(config.Alerts{Webhook: config.AlertWebhook{URL: "http://127.0.0.1:1/hook"}, Notify: config.AlertNotify{PublicURL: "https://k.local"}}, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.reg.SetAlerts(eng)

	req := r.accepted(r.alice, "a", deleteOrders, "Replaced by orders.v2")
	got := outgoing(t, r)
	if len(got) != 1 || got[0].Phase != alerts.PhaseApproval || got[0].Approval == nil || got[0].Approval.State != "pending" ||
		got[0].Approval.Author != "alice" || got[0].Approval.Target != "orders" || got[0].Approval.Reason != "Replaced by orders.v2" || got[0].Cluster != "a" {
		t.Fatalf("the request: %+v", got)
	}
	if got[0].Link != "https://k.local/c/a/approvals" {
		t.Errorf("link: %q", got[0].Link)
	}
	if status, out := r.carol.do("POST", approvalPath("a", req.ID, "refuse"), map[string]string{"reason": "keep it"}); status != 200 {
		t.Fatalf("refuse: %d %s", status, out)
	}
	got = outgoing(t, r)
	if len(got) != 2 || got[1].Approval.State != "refused" || got[1].Approval.DecidedBy != "carol" || got[1].Approval.DecisionReason != "keep it" ||
		got[1].Link != "https://k.local/c/a/approvals?state=refused" {
		t.Fatalf("the decision: %+v", got)
	}
	// Withdrawn by its author: nothing is told.
	other := r.accepted(r.alice, "a", deleteOrders, "again")
	if status, out := r.alice.do("POST", approvalPath("a", other.ID, "withdraw"), struct{}{}); status != 200 {
		t.Fatalf("withdraw: %d %s", status, out)
	}
	if got = outgoing(t, r); len(got) != 3 {
		t.Errorf("a withdrawal is told: %d messages", len(got))
	}
	// Approved: one message that tells the outcome.
	third := r.accepted(r.alice, "a", deleteOrders, "third")
	if status, out := r.approve(r.carol, "a", third.ID, "orders"); status != 200 {
		t.Fatalf("approve: %d %s", status, out)
	}
	got = outgoing(t, r)
	if len(got) != 5 || got[4].Approval.State != "executed" || got[4].Approval.DecidedBy != "carol" || got[4].Link != "https://k.local/c/a/approvals?state=executed" {
		t.Fatalf("the outcome: %+v", got)
	}
	// What the message holds is a short list: no request, no preview.
	rows, _ := r.st.Meta.Query(`SELECT payload FROM alert_outbox`)
	defer rows.Close()
	for rows.Next() {
		var p string
		rows.Scan(&p)
		for _, bad := range []string{"fingerprint", "preview", `"request"`, "secret"} {
			if strings.Contains(p, bad) {
				t.Errorf("%q in %s", bad, p)
			}
		}
	}
}

// A request approved and run whose result is the one kept for an action Kafka did not answer is told with that said.
func TestApprovalToldAsUnknownWhenKafkaDidNotAnswer(t *testing.T) {
	r := newApprovalRig(t)
	eng := alerts.New(config.Alerts{Webhook: config.AlertWebhook{URL: "http://127.0.0.1:1/hook"}}, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.reg.SetAlerts(eng)
	h := &handlers{reg: r.reg}
	req := store.Approval{ID: 4, Cluster: "a", Kind: "topic.delete", Target: "orders", Author: "alice"}
	h.tellApproval(t.Context(), req, store.ApprovalFailed, "carol", "", store.UnknownResult+"no answer")
	h.tellApproval(t.Context(), req, store.ApprovalFailed, "carol", "", "boom")
	got := outgoing(t, r)
	if len(got) != 2 || !got[0].Approval.Unknown || got[1].Approval.Unknown {
		t.Fatalf("messages: %+v", got)
	}
}

// A removal of leaders is a placement.leaders with away: the message stored then read again says that gesture, and an election does not.
func TestApprovalOfARemovalOfLeadersKeepsItsGesture(t *testing.T) {
	r := newApprovalRig(t)
	eng := alerts.New(config.Alerts{Webhook: config.AlertWebhook{URL: "http://127.0.0.1:1/hook"}}, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.reg.SetAlerts(eng)
	h := &handlers{reg: r.reg}
	away := store.Approval{ID: 5, Cluster: "a", Kind: actLeaders, Target: "a", Author: "alice", Request: []byte(`{"away":[2]}`)}
	elect := store.Approval{ID: 6, Cluster: "a", Kind: actLeaders, Target: "a", Author: "alice", Request: []byte(`{}`)}
	h.tellApproval(t.Context(), away, alerts.ApprovalAsked, "", "", "")
	h.tellApproval(t.Context(), elect, alerts.ApprovalAsked, "", "", "")
	balance := store.Approval{ID: 7, Cluster: "a", Kind: actLeaders, Target: "a", Author: "alice", Request: []byte(`{"balance":true}`)}
	h.tellApproval(t.Context(), balance, alerts.ApprovalAsked, "", "", "")
	got := outgoing(t, r)
	if len(got) != 3 || got[0].Approval.Gesture != "placement.leadersAway" || got[1].Approval.Gesture != "" || got[2].Approval.Gesture != "placement.leadersBalance" {
		t.Fatalf("gestures: %+v", got)
	}
}
