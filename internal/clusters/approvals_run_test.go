package clusters

import (
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/store"
)

// A request is taken before its action runs. When the outcome cannot be written, the request is
// not approvable a second time (the action does not run twice), it reads "running", and the next
// sweep fails it, with the audit trail saying so.
func TestAnApprovalWhoseOutcomeIsNotWrittenDoesNotRunTwice(t *testing.T) {
	r := newApprovalRig(t)
	req := r.accepted(r.alice, "a", deleteOrders, "")
	fp := r.detail(r.carol, "a", req.ID).PreviewNow.Fingerprint

	// The base refuses to write an outcome.
	if _, err := r.st.Meta.Exec(`CREATE TRIGGER no_outcome BEFORE UPDATE ON approval_request WHEN NEW.state IN ('executed', 'failed')
		BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	if status, out := r.approveWith(r.carol, "a", req.ID, fp, "orders"); status != 200 || !strings.Contains(out, `"state":"running"`) {
		t.Fatalf("approve: %d %s", status, out)
	}
	if r.topicExists("a", "orders") {
		t.Fatal("the topic is still there")
	}
	if row := r.state("a", req.ID); row.State != store.ApprovalRunning || row.DecidedBy != "carol" {
		t.Fatalf("stored: %+v", row)
	}

	// Not decided again, by anyone, and counted nowhere as waiting.
	if status, out := r.approveWith(r.carol, "a", req.ID, fp, "orders"); status != 409 || !strings.Contains(out, "approval_decided") {
		t.Errorf("approved twice: %d %s", status, out)
	}
	if status, out := r.alice.do("POST", approvalPath("a", req.ID, "withdraw"), struct{}{}); status != 409 {
		t.Errorf("withdrawn while running: %d %s", status, out)
	}
	if status, out := r.carol.do("POST", approvalPath("a", req.ID, "refuse"), map[string]string{"reason": "no"}); status != 409 {
		t.Errorf("refused while running: %d %s", status, out)
	}
	if len(r.auditsOf("action.topic.delete")) != 1 {
		t.Errorf("the action ran %d times", len(r.auditsOf("action.topic.delete")))
	}
	if items, counts := r.list(r.alice, "a", "?state=running"); len(items) != 1 || items[0].State != store.ApprovalRunning || items[0].CanDecide || counts["running"] != 1 || counts["pending"] != 0 {
		t.Errorf("running: %+v %v", items, counts)
	}

	// A sweep finds it running with nothing running it (here and after a restart alike).
	if _, err := r.st.Meta.Exec(`DROP TRIGGER no_outcome`); err != nil {
		t.Fatal(err)
	}
	r.reg.expireApprovals(t.Context())
	row := r.state("a", req.ID)
	if row.State != store.ApprovalFailed || row.Result != store.InterruptedResult || row.DecidedBy != "carol" || row.Decided == 0 {
		t.Errorf("interrupted: %+v", row)
	}
	e := r.auditsOf("approval.interrupted")
	if len(e) != 1 || e[0].Actor != "system" || e[0].Target != "a/orders" ||
		!strings.Contains(string(e[0].Details), `"requested_by":"alice"`) || !strings.Contains(string(e[0].Details), `"approved_by":"carol"`) {
		t.Errorf("audit: %+v", e)
	}
	// Once.
	r.reg.expireApprovals(t.Context())
	if len(r.auditsOf("approval.interrupted")) != 1 {
		t.Error("interrupted twice")
	}
}

// What a stop of Koncierge left running (a request in the base that nothing runs) fails at the
// first sweep, and what waits is left alone.
func TestARequestLeftRunningByAStopFailsAtTheNextSweep(t *testing.T) {
	r := newApprovalRig(t)
	left := r.accepted(r.alice, "a", deleteOrders, "")
	waiting := r.accepted(r.alice, "a", actionBody{Kind: actTopicDelete, Topic: "payments"}, "")
	if ok, err := r.st.ReserveApproval(t.Context(), left.ID, "carol"); !ok || err != nil {
		t.Fatalf("reserve: %v %v", ok, err)
	}
	r.reg.expireApprovals(t.Context())
	if row := r.state("a", left.ID); row.State != store.ApprovalFailed || row.Result != store.InterruptedResult {
		t.Errorf("left: %+v", row)
	}
	if r.state("a", waiting.ID).State != store.ApprovalPending {
		t.Error("a request that waits was failed")
	}
	if !r.topicExists("a", "orders") {
		t.Error("the sweep touched the cluster")
	}
}

// The key of a message to produce is content: the preview that the request keeps does not carry it,
// and the summary of the preview of now does not either: its author and its approver read it, with
// the value, in the content of the preview of now, once, and the size stays. No rule of the masking aims at the topic here, so the
// digest stays too (26-X2; with a rule on the topic it does not, see produce_journal_test.go).
func TestARequestToProduceKeepsNoKeyInItsPreview(t *testing.T) {
	r := newApprovalRig(t)
	req := r.accepted(r.alice, "b", actionBody{Kind: actProduce, Topic: "orders", Key: "key-4711", Value: `{"v":"value-4712"}`}, "")
	row := r.state("b", req.ID)
	if strings.Contains(string(row.Preview), "key-4711") || strings.Contains(string(row.Preview), "value-4712") || !strings.Contains(string(row.Preview), `"sha256":"`+hexSum(`{"v":"value-4712"}`)) || !strings.Contains(string(row.Preview), `"size"`) {
		t.Errorf("the kept preview: %s", row.Preview)
	}
	for _, who := range []*person{r.alice, r.carol} {
		_, out := who.do("GET", fmt.Sprintf("/api/v1/clusters/b/approvals/%d", req.ID), nil)
		if strings.Count(out, "key-4711") != 1 || strings.Count(out, "value-4712") != 1 || !strings.Contains(out, `"sha256":"`+hexSum(`{"v":"value-4712"}`)) {
			t.Errorf("the detail: %s", out)
		}
	}
	if status, out := r.approve(r.carol, "b", req.ID, ""); status != 200 {
		t.Fatalf("approve: %d %s", status, out)
	}
	if got := r.state("b", req.ID); strings.Contains(string(got.Preview), "key-4711") {
		t.Errorf("the preview after the run: %s", got.Preview)
	}
}
