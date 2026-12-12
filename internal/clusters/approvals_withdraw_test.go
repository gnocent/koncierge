package clusters

import (
	"strings"
	"testing"

	"koncierge/internal/store"
)

// Only the author takes a request back: another operator is told so, with a code of its own (not the
// generic forbidden, which the screen words as "reserved for operators"), and the request stays pending.
func TestApprovalWithdrawIsForTheAuthor(t *testing.T) {
	r := newApprovalRig(t)
	req := r.accepted(r.alice, "a", deleteOrders, "")
	if status, out := r.carol.do("POST", approvalPath("a", req.ID, "withdraw"), struct{}{}); status != 403 || !strings.Contains(out, "approval_not_author") {
		t.Errorf("another operator withdraws: %d %s", status, out)
	}
	if r.state("a", req.ID).State != store.ApprovalPending {
		t.Error("a refused withdrawal changed the request")
	}
	if status, out := r.alice.do("POST", approvalPath("a", req.ID, "withdraw"), struct{}{}); status != 200 {
		t.Errorf("the author withdraws: %d %s", status, out)
	}
}
