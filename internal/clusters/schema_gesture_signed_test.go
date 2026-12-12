package clusters

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/store"
)

// A deletion and a request that was approved leave their trace in the history of the subject, signed: the person who did it, and for
// the request its author and the person who approved it, with the number of the request. A reader sees who; the entry of the journal
// is for an operator.
func TestADeletionAndAnApprovedRequestAreSignedInTheHistory(t *testing.T) {
	dir := ldaptest.Start(t)
	cluster := func(id, approval string) string {
		return fmt.Sprintf(`
  - id: %s
    sim: small
    schema_registry: {sim: true}
    actions: {enabled: true%s}
    access: {operator_groups: ["%s", "%s"], reader_groups: ["%s"]}`, id, approval, ldaptest.OperatorGroupDN, ldaptest.UnusedGroupDN, ldaptest.ReaderGroupDN)
	}
	r := serveRoles(t, fmt.Sprintf(`
auth:
  mode: ldap
  ldap:
    url: %s
    ca_file: %s
    bind_dn: %s
    bind_password: %s
    user_base_dn: %s
    group_base_dn: %s
    reader_groups: ["%s"]
clusters:%s%s
`, dir.URL, filepath.ToSlash(dir.CAFile), ldaptest.ServiceDN, ldaptest.ServicePass, ldaptest.PeopleBase, ldaptest.GroupBase, ldaptest.ReaderGroupDN,
		cluster("a", ", approval: [ecosystem]"), cluster("b", "")))
	ar := &approvalRig{rolesRig: r, alice: r.must("alice", ldaptest.AlicePassword), carol: r.must("carol", ldaptest.CarolPassword), bob: r.must("bob", ldaptest.BobPassword)}
	for _, id := range []string{"a", "b"} {
		c, _ := r.reg.Get(id)
		c.CollectSchemas(t.Context())
	}
	rows := func(cluster, subject string) []store.SchemaChange {
		t.Helper()
		c, _ := r.reg.Get(cluster)
		out, err := c.hist.SchemaChanges(t.Context(), subject)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}

	// a deletion that nobody has to approve: signed by the person who made it
	if status, out := ar.submit(ar.alice, "b", actionBody{Kind: actSchemaDelete, Subject: "orders-value", Scope: scopeVersion, Version: 1}, ""); status != 200 {
		t.Fatalf("deletion: %d %s", status, out)
	}
	d := find(rows("b", "orders-value"), store.SchemaSoftDeleted, 1)
	if d == nil || d.Source != store.SchemaSourceGesture || d.Actor != "alice" || d.Approver != "" || d.ApprovalID != 0 || d.AtMs != r.clk.Now().UnixMilli() {
		t.Fatalf("a deletion: %+v", d)
	}

	// a request that waits for an approval: nothing is written until it is approved, then it carries who asked and who approved
	deletion := actionBody{Kind: actSchemaDelete, Subject: "orders-value", Scope: scopeVersion, Version: 1}
	asked := ar.accepted(ar.alice, "a", deletion, "obsolete")
	if find(rows("a", "orders-value"), store.SchemaSoftDeleted, 1) != nil {
		t.Fatal("the deletion was written while its request waited")
	}
	if status, out := ar.approve(ar.carol, "a", asked.ID, ""); status != 200 {
		t.Fatalf("approval: %d %s", status, out)
	}
	d = find(rows("a", "orders-value"), store.SchemaSoftDeleted, 1)
	if d == nil || d.Source != store.SchemaSourceGesture || d.Actor != "alice" || d.Approver != "carol" || d.ApprovalID != asked.ID {
		t.Fatalf("an approved deletion: %+v", d)
	}
	// and a version registered through a request, which is not the one that was there
	reg := ar.accepted(ar.alice, "a", register("orders-value", orderCompatible), "")
	if status, out := ar.approve(ar.carol, "a", reg.ID, ""); status != 200 {
		t.Fatalf("approval of the registration: %d %s", status, out)
	}
	v3 := find(rows("a", "orders-value"), store.SchemaRegistered, 3)
	if v3 == nil || v3.Actor != "alice" || v3.Approver != "carol" || v3.ApprovalID != reg.ID || v3.Source != store.SchemaSourceGesture {
		t.Fatalf("an approved registration: %+v", v3)
	}

	// what the history says, to a reader and to an operator
	for who, wantJournal := range map[*person]string{ar.bob: "", ar.carol: "a/orders-value"} {
		status, body := who.do("GET", "/api/v1/clusters/a/schemas/orders-value/history", nil)
		var h historyOut
		if err := json.Unmarshal([]byte(body), &h); status != 200 || err != nil {
			t.Fatalf("history: %d %s", status, body)
		}
		var seen *historyChange
		for i := range h.Changes {
			if h.Changes[i].Kind == store.SchemaSoftDeleted && h.Changes[i].Version == 1 {
				seen = &h.Changes[i]
			}
		}
		if seen == nil || seen.Actor != "alice" || seen.Approver != "carol" || seen.ApprovalID != asked.ID || seen.Precision != precisionExact || seen.Journal != wantJournal {
			t.Errorf("seen by %v: %+v (journal %q wanted)", who == ar.carol, seen, wantJournal)
		}
	}
}
