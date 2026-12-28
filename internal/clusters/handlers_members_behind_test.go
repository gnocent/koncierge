package clusters

import (
	"testing"

	"koncierge/internal/diag"
)

// The page of a group says what each member reads and how late it is, and how many members are behind.
func TestTheGroupRouteServesTheMembersBehind(t *testing.T) {
	r := newRig(t)
	r.run(48)
	var page struct {
		Balance diag.Balance `json:"balance"`
	}
	r.get("/api/v1/clusters/demo/groups/clickstream-agg", &page)
	b := page.Balance
	if b.Behind == nil || *b.Behind == 0 || len(b.Members) == 0 {
		t.Fatalf("balance: %+v", b)
	}
	for _, m := range b.Members {
		if m.Read == nil || m.Lag == nil || m.BehindMs == nil {
			t.Errorf("member %s: %+v", m.ID, m)
		}
	}
}
