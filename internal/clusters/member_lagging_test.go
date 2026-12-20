package clusters

import (
	"fmt"
	"testing"

	"koncierge/internal/diag"
)

// On the preset convergence, from the collection to the page of the group: the member that stays behind is dated in `lagging`
// (not in the topology), the problem group_member_lagging stands once it has been so for a minute, and the group at rest says
// nothing. A view at a date has no `lagging`. The group is stable first (nobody behind), then a member arrives (5 minutes after
// the creation); the member behind has one partition to give up, the one the newcomer waits for.
func TestTheMemberBehindOfTheConvergenceSetIsDatedAndRaisesTheProblemAfterAMinute(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: convergence\n")
	r.run(2) // 30 s: the group is still stable
	lagging := func(group, query string) map[string]int64 {
		t.Helper()
		var g struct {
			Lagging map[string]int64 `json:"lagging"`
		}
		if status := r.get("/api/v1/clusters/demo/groups/"+group+query, &g); status != 200 {
			t.Fatalf("%s: status %d", group, status)
		}
		return g.Lagging
	}
	raised := func() *diag.Issue {
		t.Helper()
		var is struct {
			Items []diag.Issue `json:"items"`
		}
		r.get("/api/v1/clusters/demo/issues", &is)
		for i := range is.Items {
			if is.Items[i].Kind == diag.KindMemberLagging {
				return &is.Items[i]
			}
		}
		return nil
	}
	if before := lagging("orders-enrichment", ""); before != nil {
		t.Fatalf("lagging while stable: %v", before)
	}
	r.run(22) // 6 min: the fourth member has arrived
	got := lagging("orders-enrichment", "")
	if len(got) != 1 {
		t.Fatalf("lagging after the arrival: %v, want the one member behind", got)
	}
	if iss := raised(); iss != nil {
		t.Fatalf("problem after 30 s: %+v", iss)
	}
	r.run(5) // 1 min 15 s of delay
	iss := raised()
	if iss == nil || len(iss.Items) != 1 || iss.Items[0].Name != "orders-enrichment" || iss.Items[0].Value != 1 || iss.Severity != diag.Warn {
		t.Fatalf("problem after 75 s behind: %+v", iss)
	}
	for id, at := range got {
		if (*iss.Items[0].Lagging)[id] != at || iss.Items[0].Since != at {
			t.Errorf("member %s: dated %d on the page, %+v in the problem", id, at, iss.Items[0])
		}
	}
	// To give up: the member behind has the partition the newcomer awaits; the others have no such field.
	var page struct {
		Group struct {
			Members []struct {
				ID       string              `json:"id"`
				Target   map[string][]int32  `json:"target"`
				ToGiveUp *map[string][]int32 `json:"to_give_up"`
			} `json:"members"`
		} `json:"group"`
	}
	r.get("/api/v1/clusters/demo/groups/orders-enrichment", &page)
	if len(page.Group.Members) != 4 {
		t.Fatalf("members: %d, want 4", len(page.Group.Members))
	}
	awaited := page.Group.Members[3].Target["orders"]
	for _, m := range page.Group.Members {
		if _, behind := got[m.ID]; !behind {
			if m.ToGiveUp != nil {
				t.Errorf("member %s is up to date and has to_give_up %v", m.ID, *m.ToGiveUp)
			}
			continue
		}
		if m.ToGiveUp == nil || len((*m.ToGiveUp)["orders"]) != 1 || len(awaited) != 1 || (*m.ToGiveUp)["orders"][0] != awaited[0] {
			t.Errorf("member behind %s: to_give_up %v, want the partition the newcomer awaits %v", m.ID, m.ToGiveUp, awaited)
		}
	}
	if stable := lagging("payments-ledger-sync", ""); stable != nil {
		t.Errorf("the group at rest has lagging %v", stable)
	}
	if past := lagging("orders-enrichment", fmt.Sprintf("?at=%d", r.clk.Now().UnixMilli()-60_000)); past != nil {
		t.Errorf("lagging in a view at a date: %v", past)
	}
}
