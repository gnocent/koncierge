package clusters

import (
	"fmt"
	"testing"
	"time"

	"koncierge/internal/security"
)

// What the collection reads of the ACLs, it tells: the ACLs that an action of the Security screen creates are in
// the journal as "by Koncierge", with the entry of the audit trail that holds them and who ran it, and the state of
// the follow-up is in the answer of the screen (followed once a reading was made, pending before).
func TestACLsCreatedByAnActionAreToldByKoncierge(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    sasl: {mechanism: SCRAM-SHA-512, username: koncierge, password: x}\n    actions: {enabled: true, security: true}\n")
	r.run(1)
	var overview struct {
		ACLs struct {
			Tracking struct {
				State string `json:"state"`
				At    int64  `json:"at"`
			} `json:"tracking"`
		} `json:"acls"`
	}
	r.get("/api/v1/clusters/demo/security", &overview)
	if overview.ACLs.Tracking.State != "pending" {
		t.Errorf("before the first reading: %+v", overview.ACLs.Tracking)
	}
	r.c.coll.CollectACLs(r.ctx) // the reference
	r.get("/api/v1/clusters/demo/security", &overview)
	if got := overview.ACLs.Tracking; got.State != "ok" || got.At == 0 {
		t.Errorf("after it: %+v", got)
	}

	r.apply(actionBody{Kind: actACLCreate, Recipe: &security.Recipe{Kind: security.Producer, Principal: "User:newcomer", Topic: "orders"}})
	entry := r.lastAudit()
	r.clk.Advance(30 * time.Second)
	r.c.coll.CollectTopology(r.ctx) // the capture that dates the events
	r.c.coll.CollectACLs(r.ctx)

	var page struct {
		Items []struct {
			Type, Subject, Severity string
			Details                 struct {
				Principal string `json:"principal"`
				By        string `json:"by"`
				Actor     string `json:"actor"`
				AuditID   int64  `json:"audit_id"`
			}
		} `json:"items"`
	}
	from, to := t0.Add(-time.Hour).UnixMilli(), r.clk.Now().UnixMilli()+1000
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/events?types=acl_added,acl_removed&limit=50&from=%d&to=%d", from, to), &page); status != 200 {
		t.Fatalf("status %d", status)
	}
	if len(page.Items) != 3 { // a producer: Write, Describe and IdempotentWrite
		t.Fatalf("%d events: %+v", len(page.Items), page.Items)
	}
	for _, it := range page.Items {
		d := it.Details
		if it.Type != "acl_added" || it.Severity != "info" || d.Principal != "User:newcomer" || d.By != "koncierge" || d.AuditID != entry.ID || d.Actor != entry.Actor {
			t.Errorf("event: %+v (entry %d by %s)", it, entry.ID, entry.Actor)
		}
	}
}
