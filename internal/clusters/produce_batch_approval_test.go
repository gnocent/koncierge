package clusters

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/store"
)

// A batch waits whole for the second operator: the request keeps the messages until the decision, its
// kept preview carries the key of none of them nor their value, its author and its approver read them in
// the preview of now (see approvals_produce_content_test.go), and what is approved is written, all of it.
func TestApprovalOfABatchKeepsTheMessagesAndShowsThemToItsOperators(t *testing.T) {
	r := newApprovalRig(t)
	body := batchOf(3)
	body.Messages[1].Value = `{"secret":"s3cr3t-value"}`
	req := r.accepted(r.alice, "b", body, "")
	row := r.state("b", req.ID)
	if !strings.Contains(string(row.Request), "s3cr3t-value") || !strings.Contains(string(row.Request), "cus-10000") {
		t.Fatalf("the request lost the messages: %s", row.Request)
	}
	for _, leak := range []string{"s3cr3t-value", "cus-10000", "cus-"} {
		if strings.Contains(string(row.Preview), leak) {
			t.Errorf("the kept preview shows %q: %s", leak, row.Preview)
		}
	}
	// No rule of the masking aims at orders: the kept preview keeps the digests, never the keys (26-X2).
	if !strings.Contains(string(row.Preview), `"count":3`) || !strings.Contains(string(row.Preview), `"sha256"`) {
		t.Errorf("the kept preview: %s", row.Preview)
	}
	for _, who := range []*person{r.alice, r.carol} {
		_, out := who.do("GET", fmt.Sprintf("/api/v1/clusters/b/approvals/%d", req.ID), nil)
		// Once each in the content of the preview of now, and the digests in the two previews (26-X2: no rule aims at the topic).
		if strings.Count(out, "s3cr3t-value") != 1 || strings.Count(out, "cus-10000") != 1 || !strings.Contains(out, `"sha256"`) {
			t.Errorf("the detail: %s", out)
		}
	}
	if status, out := r.approve(r.carol, "b", req.ID, ""); status != 200 {
		t.Fatalf("approve: %d %s", status, out)
	}
	if got := r.state("b", req.ID); got.State != store.ApprovalExecuted || string(got.Request) != "{}" {
		t.Errorf("stored: %+v", got)
	}
	for _, e := range r.audits() {
		if strings.Contains(string(e.Details), "s3cr3t-value") {
			t.Errorf("the content is in the journal: %s %s", e.Action, e.Details)
		}
	}
}

// A request that was made while production was open is not run once the cluster closed it.
func TestApprovalOfABatchIsRefusedOnceTheClusterClosedProduction(t *testing.T) {
	r := newApprovalRig(t)
	req := r.accepted(r.alice, "b", batchOf(2), "")
	c := r.mustCluster("b")
	c.Cfg.Actions.Produce = false
	status, out := r.approve(r.carol, "b", req.ID, "")
	if status != 403 || !strings.Contains(out, "produce_actions_disabled") {
		t.Errorf("approved on a closed cluster: %d %s", status, out)
	}
	if got := r.state("b", req.ID); got.State != store.ApprovalPending {
		t.Errorf("the request was taken: %+v", got)
	}
}

// The messages of a batch that nobody approved are gone with the day: before the sweep a request past
// its date gives no content and cannot be approved (nothing is written), and once the sweep ran the row
// holds none, as for a request that was refused or withdrawn.
func TestExpiredBatchKeepsNoMessagesAndCannotBeApproved(t *testing.T) {
	r := newApprovalRig(t)
	body := batchOf(3)
	body.Messages[2].Value = `{"secret":"s3cr3t-value"}`
	req := r.accepted(r.alice, "b", body, "")
	r.clk.Advance(store.ApprovalTTL + time.Second)
	// Not swept yet: expired for the readers, with no content.
	if row := r.state("b", req.ID); row.State != store.ApprovalExpired || strings.Contains(string(row.Request), "s3cr3t-value") || strings.Contains(string(row.Request), "cus-") {
		t.Errorf("lazily expired: %s %s", row.State, row.Request)
	}
	carol := r.must("carol", ldaptest.CarolPassword) // the session of the first one lapsed with the day
	if status, out := r.approveWith(carol, "b", req.ID, "x", ""); status != 409 || len(r.auditsOf("action.message.produce"))+len(r.auditsOf("action.started.message.produce")) != 0 {
		t.Errorf("approved after the date: %d %s", status, out)
	}
	r.reg.expireApprovals(t.Context())
	if row := r.state("b", req.ID); row.State != store.ApprovalExpired || string(row.Request) != "{}" {
		t.Errorf("swept: %s %s", row.State, row.Request)
	}
}
