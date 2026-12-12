package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/store"
)

func approvalPath(cluster string, id int64, verb string) string {
	return fmt.Sprintf("/api/v1/clusters/%s/approvals/%d/%s", cluster, id, verb)
}

// approve sends the approval of a request with the fingerprint of the preview of now that who saw.
func (r *approvalRig) approve(who *person, cluster string, id int64, confirm string) (int, string) {
	r.t.Helper()
	d := r.detail(who, cluster, id)
	fp := ""
	if d.PreviewNow != nil {
		fp = d.PreviewNow.Fingerprint
	}
	return r.approveWith(who, cluster, id, fp, confirm)
}

func (r *approvalRig) approveWith(who *person, cluster string, id int64, fingerprint, confirm string) (int, string) {
	return who.do("POST", approvalPath(cluster, id, "approve"), map[string]string{"fingerprint": fingerprint, "confirm": confirm})
}

func (r *approvalRig) state(cluster string, id int64) store.Approval {
	r.t.Helper()
	a, err := r.st.Approval(r.t.Context(), cluster, id)
	if err != nil {
		r.t.Fatal(err)
	}
	return a
}

// audits gives the entries of the journal, the latest first.
func (r *approvalRig) audits() []store.AuditEntry {
	r.t.Helper()
	entries, err := r.st.Audits(r.t.Context(), 100, 0)
	if err != nil {
		r.t.Fatal(err)
	}
	return entries
}

func (r *approvalRig) auditsOf(action string) []store.AuditEntry {
	var out []store.AuditEntry
	for _, e := range r.audits() {
		if e.Action == action {
			out = append(out, e)
		}
	}
	return out
}

func TestApprovalApproveRunsTheAction(t *testing.T) {
	r := newApprovalRig(t)
	req := r.accepted(r.alice, "a", deleteOrders, "")
	status, out := r.approve(r.carol, "a", req.ID, "orders")
	var got struct {
		Approval approvalOut `json:"approval"`
	}
	json.Unmarshal([]byte(out), &got)
	if status != 200 || got.Approval.State != store.ApprovalExecuted || got.Approval.DecidedBy != "carol" || got.Approval.Decided == 0 || got.Approval.CanDecide {
		t.Fatalf("approve: %d %s", status, out)
	}
	if r.topicExists("a", "orders") {
		t.Error("the topic is still there")
	}
	// The journal keeps the name of the action, under the approver, and says who asked.
	ran := r.auditsOf("action.topic.delete")
	if len(ran) != 1 || ran[0].Actor != "carol" || ran[0].Target != "a/orders" {
		t.Fatalf("audit: %+v", ran)
	}
	var d map[string]any
	json.Unmarshal([]byte(ran[0].Details), &d)
	if d["requested_by"] != "alice" || d["approval"] != float64(req.ID) || d["before"] == nil {
		t.Errorf("details: %s", ran[0].Details)
	}
	if row := r.state("a", req.ID); row.State != store.ApprovalExecuted || row.DecidedBy != "carol" {
		t.Errorf("stored: %+v", row)
	}
	if items, counts := r.list(r.alice, "a", "?state=executed"); len(items) != 1 || counts["executed"] != 1 || counts["pending"] != 0 {
		t.Errorf("executed: %+v %v", items, counts)
	}
	// Decided once.
	if status, out := r.approveWith(r.carol, "a", req.ID, "x", "orders"); status != 409 || !strings.Contains(out, "approval_decided") {
		t.Errorf("approved twice: %d %s", status, out)
	}
}

// A message that waited is produced once approved, and its content goes with the wait.
func TestApprovalApproveProducesAMessage(t *testing.T) {
	r := newApprovalRig(t)
	req := r.accepted(r.alice, "b", actionBody{Kind: actProduce, Topic: "orders", Key: "k", Value: `{"secret":"s3cr3t-value"}`}, "")
	status, out := r.approve(r.carol, "b", req.ID, "")
	if status != 200 || !strings.Contains(out, `"offset"`) {
		t.Fatalf("approve: %d %s", status, out)
	}
	row := r.state("b", req.ID)
	if row.State != store.ApprovalExecuted || string(row.Request) != "{}" || !strings.Contains(row.Result, "offset") {
		t.Errorf("stored: %+v", row)
	}
	for _, e := range r.audits() {
		if strings.Contains(string(e.Details), "s3cr3t-value") {
			t.Errorf("the content is in the journal: %s %s", e.Action, e.Details)
		}
	}
	if len(r.auditsOf("action.message.produce")) != 1 {
		t.Errorf("audit: %+v", r.audits())
	}
}

func TestApprovalDecisionsAreForAnotherOperator(t *testing.T) {
	r := newApprovalRig(t)
	req := r.accepted(r.alice, "a", deleteOrders, "")
	if status, out := r.approveWith(r.alice, "a", req.ID, r.detail(r.alice, "a", req.ID).PreviewNow.Fingerprint, "orders"); status != 403 || !strings.Contains(out, "approval_own") {
		t.Errorf("the author approves: %d %s", status, out)
	}
	if status, out := r.alice.do("POST", approvalPath("a", req.ID, "refuse"), map[string]string{"reason": "no"}); status != 403 || !strings.Contains(out, "approval_own") {
		t.Errorf("the author refuses: %d %s", status, out)
	}
	if status, out := r.bob.do("POST", approvalPath("a", req.ID, "approve"), map[string]string{"fingerprint": "x"}); status != 403 {
		t.Errorf("a reader approves: %d %s", status, out)
	}
	if status, out := r.bob.do("POST", approvalPath("a", req.ID, "refuse"), map[string]string{"reason": "no"}); status != 403 {
		t.Errorf("a reader refuses: %d %s", status, out)
	}
	if !r.topicExists("a", "orders") || r.state("a", req.ID).State != store.ApprovalPending {
		t.Error("a refused decision changed something")
	}
}

func TestApprovalApproveChecksWhatExecuteChecks(t *testing.T) {
	r := newApprovalRig(t)
	req := r.accepted(r.alice, "a", deleteOrders, "")
	fp := r.detail(r.carol, "a", req.ID).PreviewNow.Fingerprint

	if status, out := r.approveWith(r.carol, "a", req.ID, "stale", "orders"); status != 409 || !strings.Contains(out, "plan_stale") {
		t.Errorf("stale: %d %s", status, out)
	}
	if status, out := r.approveWith(r.carol, "a", req.ID, "", "orders"); status != 409 || !strings.Contains(out, "plan_stale") {
		t.Errorf("no fingerprint: %d %s", status, out)
	}
	if status, out := r.approveWith(r.carol, "a", req.ID, fp, "order"); status != 400 || !strings.Contains(out, "confirm_mismatch") {
		t.Errorf("wrong name: %d %s", status, out)
	}
	if status, out := r.approveWith(r.carol, "a", req.ID, fp, ""); status != 400 || !strings.Contains(out, "confirm_mismatch") {
		t.Errorf("no name: %d %s", status, out)
	}
	if !r.topicExists("a", "orders") || r.state("a", req.ID).State != store.ApprovalPending {
		t.Fatal("a refused approval changed something")
	}
}

func (r *approvalRig) mustCluster(id string) *Cluster {
	c, ok := r.reg.Get(id)
	if !ok {
		r.t.Fatal("no cluster " + id)
	}
	return c
}

// What blocks the preview of now forbids the approval; so does a request whose target is gone.
func TestApprovalApproveRefusesABlockedPreview(t *testing.T) {
	r := newApprovalRig(t)
	create := actionBody{Kind: actTopicCreate, Topic: "fresh", Partitions: 1, Replication: 1}
	req := r.accepted(r.alice, "b", create, "")
	if err := r.mustCluster("b").src.TopicCreate(t.Context(), "fresh", 1, 1, nil); err != nil {
		t.Fatal(err)
	}
	if status, out := r.approve(r.carol, "b", req.ID, ""); status != 409 || !strings.Contains(out, "plan_blocked") || !strings.Contains(out, "topic_exists") {
		t.Errorf("blocked: %d %s", status, out)
	}
	if r.state("b", req.ID).State != store.ApprovalPending {
		t.Error("a blocked approval decided the request")
	}

	gone := r.accepted(r.alice, "a", deleteOrders, "")
	if err := r.mustCluster("a").src.TopicDelete(t.Context(), "orders"); err != nil {
		t.Fatal(err)
	}
	// v13 relecture : le cadre range le topic disparu parmi les aperçus bloqués.
	if status, out := r.approveWith(r.carol, "a", gone.ID, "whatever", "orders"); status != 409 || !strings.Contains(out, "plan_blocked") {
		t.Errorf("topic gone: %d %s", status, out)
	}
	if r.state("a", gone.ID).State != store.ApprovalPending {
		t.Error("the request left pending")
	}
	if len(r.auditsOf("action.topic.delete")) != 0 || len(r.auditsOf("action.topic.create")) != 0 {
		t.Error("an action ran")
	}
}

func TestApprovalRefusal(t *testing.T) {
	r := newApprovalRig(t)
	req := r.accepted(r.alice, "a", deleteOrders, "")
	refuse := func(who *person, reason string) (int, string) {
		return who.do("POST", approvalPath("a", req.ID, "refuse"), map[string]string{"reason": reason})
	}
	for name, reason := range map[string]string{"empty": "", "blank": "  ", "two lines": "a\nb", "long": strings.Repeat("x", 201)} {
		if status, out := refuse(r.carol, reason); status != 400 {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	if status, out := r.carol.do("POST", approvalPath("a", req.ID, "refuse"), struct{}{}); status != 400 {
		t.Errorf("no reason at all: %d %s", status, out)
	}
	if r.state("a", req.ID).State != store.ApprovalPending {
		t.Fatal("a refusal without a reason decided")
	}
	status, out := refuse(r.carol, "Still read by payments-fraud")
	var got struct {
		Approval approvalOut `json:"approval"`
	}
	json.Unmarshal([]byte(out), &got)
	if status != 200 || got.Approval.State != store.ApprovalRefused || got.Approval.DecidedBy != "carol" || got.Approval.DecisionReason != "Still read by payments-fraud" {
		t.Fatalf("refuse: %d %s", status, out)
	}
	if !r.topicExists("a", "orders") {
		t.Error("a refusal ran the action")
	}
	if e := r.auditsOf("approval.refuse"); len(e) != 1 || e[0].Actor != "carol" || e[0].Target != "a/orders" || !strings.Contains(string(e[0].Details), "payments-fraud") {
		t.Errorf("audit: %+v", e)
	}
	// Decided once, and the author reads why.
	if status, out := refuse(r.carol, "again"); status != 409 || !strings.Contains(out, "approval_decided") {
		t.Errorf("refused twice: %d %s", status, out)
	}
	if status, out := r.approveWith(r.carol, "a", req.ID, "x", "orders"); status != 409 || !strings.Contains(out, "approval_decided") {
		t.Errorf("approved after the refusal: %d %s", status, out)
	}
	if status, out := r.alice.do("POST", approvalPath("a", req.ID, "withdraw"), struct{}{}); status != 409 {
		t.Errorf("withdrawn after the refusal: %d %s", status, out)
	}
	if d := r.detail(r.alice, "a", req.ID); d.State != store.ApprovalRefused || d.DecisionReason == "" {
		t.Errorf("detail: %+v", d)
	}
}

// Two approvals at once: the action runs once.
func TestApprovalConcurrentApprovals(t *testing.T) {
	r := newApprovalRig(t)
	req := r.accepted(r.alice, "a", deleteOrders, "")
	fp := r.detail(r.carol, "a", req.ID).PreviewNow.Fingerprint
	statuses := make([]int, 4)
	bodies := make([]string, 4)
	var wg sync.WaitGroup
	for i := range statuses {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses[i], bodies[i] = r.approveWith(r.carol, "a", req.ID, fp, "orders")
		}()
	}
	wg.Wait()
	won := 0
	for i, s := range statuses {
		switch {
		case s == 200:
			won++
		case s != 409 || !strings.Contains(bodies[i], "approval_decided"):
			t.Errorf("approval %d: %d %s", i, s, bodies[i])
		}
	}
	if won != 1 {
		t.Errorf("%d approvals won", won)
	}
	if ran := r.auditsOf("action.topic.delete"); len(ran) != 1 {
		t.Errorf("the action ran %d times", len(ran))
	}
	if r.state("a", req.ID).State != store.ApprovalExecuted || r.topicExists("a", "orders") {
		t.Error("the request did not end executed")
	}
}

// An approval and a withdrawal at once: one wins, and what the cluster shows is what the winner says.
func TestApprovalApproveAgainstWithdraw(t *testing.T) {
	r := newApprovalRig(t)
	for _, topic := range []string{"orders", "payments", "hot-events", "audit-log", "clickstream"} {
		req := r.accepted(r.alice, "a", actionBody{Kind: actTopicDelete, Topic: topic}, "")
		fp := r.detail(r.carol, "a", req.ID).PreviewNow.Fingerprint
		var approved, withdrawn int
		var approvedOut, withdrawnOut string
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			approved, approvedOut = r.approveWith(r.carol, "a", req.ID, fp, topic)
		}()
		go func() {
			defer wg.Done()
			withdrawn, withdrawnOut = r.alice.do("POST", approvalPath("a", req.ID, "withdraw"), struct{}{})
		}()
		wg.Wait()
		row, there := r.state("a", req.ID), r.topicExists("a", topic)
		switch {
		case approved == 200 && withdrawn == 409 && strings.Contains(withdrawnOut, "approval_decided") && row.State == store.ApprovalExecuted && !there:
		case withdrawn == 200 && approved == 409 && strings.Contains(approvedOut, "approval_decided") && row.State == store.ApprovalWithdrawn && there:
		default:
			t.Errorf("%s: approve %d %s, withdraw %d %s, state %s, topic there %v", topic, approved, approvedOut, withdrawn, withdrawnOut, row.State, there)
		}
	}
}

// An action that fails when it runs leaves the request failed, with the message, never pending.
func TestApprovalOfAnActionThatFails(t *testing.T) {
	r := newApprovalRig(t)
	req := r.accepted(r.alice, "a", deleteOrders, "")
	c := r.mustCluster("a")
	c.src = refusing{c.src}
	status, out := r.approve(r.carol, "a", req.ID, "orders")
	if status != 502 || !strings.Contains(out, "action_failed") || !strings.Contains(out, "refused by the broker") {
		t.Fatalf("approve: %d %s", status, out)
	}
	row := r.state("a", req.ID)
	if row.State != store.ApprovalFailed || row.DecidedBy != "carol" || !strings.Contains(row.Result, "refused by the broker") {
		t.Errorf("stored: %+v", row)
	}
	if e := r.auditsOf("action.failed.topic.delete"); len(e) != 1 || e[0].Actor != "carol" || !strings.Contains(string(e[0].Details), `"requested_by":"alice"`) {
		t.Errorf("audit: %+v", e)
	}
	if status, out := r.approveWith(r.carol, "a", req.ID, "x", "orders"); status != 409 || !strings.Contains(out, "approval_decided") {
		t.Errorf("approved again: %d %s", status, out)
	}
	if items, counts := r.list(r.carol, "a", "?state=failed"); len(items) != 1 || counts["failed"] != 1 {
		t.Errorf("failed: %+v %v", items, counts)
	}
}

// The sweep writes expired on the requests that waited a day, erases their content and says so in the journal.
func TestApprovalSweepExpiresRequests(t *testing.T) {
	r := newApprovalRig(t)
	ctx := context.Background()
	produce := r.accepted(r.alice, "b", actionBody{Kind: actProduce, Topic: "orders", Value: "s3cr3t-value"}, "")
	del := r.accepted(r.alice, "a", deleteOrders, "")
	r.clk.Advance(23 * time.Hour)
	later := r.accepted(r.must("alice", ldaptest.AlicePassword), "a", actionBody{Kind: actTopicDelete, Topic: "payments"}, "")
	r.reg.expireApprovals(ctx)
	if e := r.auditsOf("approval.expire"); len(e) != 0 {
		t.Fatalf("expired before their time: %+v", e)
	}

	r.clk.Advance(time.Hour + time.Second)
	r.reg.expireApprovals(ctx)
	e := r.auditsOf("approval.expire")
	if len(e) != 2 {
		t.Fatalf("audit: %+v", e)
	}
	for _, x := range e {
		if x.Actor != "system" || (x.Target != "a/orders" && x.Target != "b/orders") || !strings.Contains(string(x.Details), `"requested_by":"alice"`) {
			t.Errorf("expiry entry: %+v %s", x, x.Details)
		}
	}
	row := r.state("b", produce.ID)
	if row.State != store.ApprovalExpired || row.Decided == 0 || string(row.Request) != "{}" {
		t.Errorf("produce: %+v %s", row, row.Request)
	}
	if r.state("a", del.ID).State != store.ApprovalExpired || r.state("a", later.ID).State != store.ApprovalPending {
		t.Error("the request of 23 hours expired, or the one of 24 did not")
	}
	// A second sweep has nothing to do, and an expired request cannot be decided.
	r.reg.expireApprovals(ctx)
	if len(r.auditsOf("approval.expire")) != 2 {
		t.Error("expired twice")
	}
	carol := r.must("carol", ldaptest.CarolPassword)
	if status, out := r.approveWith(carol, "a", del.ID, "x", "orders"); status != 409 || !strings.Contains(out, "approval_decided") {
		t.Errorf("approve an expired request: %d %s", status, out)
	}
	if status, out := carol.do("POST", approvalPath("a", del.ID, "refuse"), map[string]string{"reason": "no"}); status != 409 {
		t.Errorf("refuse an expired request: %d %s", status, out)
	}
	if !r.topicExists("a", "orders") {
		t.Error("an expired request ran")
	}
}

// A rebalance that waited is the plan that the approver saw, not another computed on the way.
func TestApprovalApprovesTheRebalanceSeen(t *testing.T) {
	r := newApprovalRig(t)
	body := actionBody{Kind: actRebalance}
	status, out := r.alice.do("POST", "/api/v1/clusters/c/actions/plan", body)
	var asked planIn
	if json.Unmarshal([]byte(out), &asked); status != 200 || len(asked.Blockers) != 0 {
		t.Fatalf("the plan of the rebalance was refused or blocked: %d %s", status, out)
	}
	req := r.accepted(r.alice, "c", body, "")
	d := r.detail(r.carol, "c", req.ID)
	if !d.CanApprove || d.PreviewNow == nil {
		t.Fatalf("detail: %+v", d)
	}
	status, out = r.approveWith(r.carol, "c", req.ID, d.PreviewNow.Fingerprint, d.PreviewNow.Confirm)
	if status != 200 {
		t.Fatalf("approve: %d %s", status, out)
	}
	if e := r.auditsOf("action.placement.rebalance"); len(e) != 1 || e[0].Actor != "carol" || !strings.Contains(string(e[0].Details), `"requested_by":"alice"`) {
		t.Errorf("audit: %+v", e)
	}
}

// A request of a cluster that the configuration no longer lists keeps its content on the disk as long as nobody sweeps it:
// the sweep takes the requests of every cluster, the configured or not (a cluster that was removed, renamed, or that fails to
// open), whether they wait past their date or were left running.
func TestApprovalSweepTakesTheRequestsOfAClusterThatIsNotConfigured(t *testing.T) {
	r := newApprovalRig(t)
	ctx := context.Background()
	ask := func(kind string) store.Approval {
		a, err := r.st.AddApproval(ctx, store.Approval{Cluster: "removed", Kind: kind, Target: "orders", Author: "alice",
			Request: []byte(`{"kind":"` + kind + `","topic":"orders","value":"s3cr3t-value"}`), Preview: []byte(`null`)})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	waiting, running := ask(actProduce), ask(actProduce)
	if ok, err := r.st.ReserveApproval(ctx, running.ID, "carol"); err != nil || !ok {
		t.Fatalf("reserve: %v %v", ok, err)
	}
	// The one that was reserved has been emptied already; the one that waits holds the content until its date.
	if row, _ := r.st.Approval(ctx, "removed", waiting.ID); !strings.Contains(string(row.Request), "s3cr3t-value") {
		t.Fatalf("the request does not hold its content: %s", row.Request)
	}
	r.clk.Advance(store.ApprovalTTL + time.Minute)
	r.reg.expireApprovals(ctx)
	row, err := r.st.Approval(ctx, "removed", waiting.ID)
	if err != nil || row.State != store.ApprovalExpired || string(row.Request) != "{}" {
		t.Errorf("the request of a cluster that is not configured: %+v %v %s", row, err, row.Request)
	}
	var onDisk string
	if err := r.st.Meta.QueryRow(`SELECT request FROM approval_request WHERE id = ?`, waiting.ID).Scan(&onDisk); err != nil || onDisk != "{}" {
		t.Errorf("on the disk: %q %v", onDisk, err)
	}
	if got, _ := r.st.Approval(ctx, "removed", running.ID); got.State != store.ApprovalFailed {
		t.Errorf("the request that was left running: %+v", got)
	}
	if len(r.auditsOf("approval.expire")) != 1 || len(r.auditsOf("approval.interrupted")) != 1 {
		t.Errorf("audit: %+v", r.audits())
	}
}
