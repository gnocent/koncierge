package clusters

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// groupApprovalRig serves the preset gestes behind the test directory, on a cluster whose family offsets waits for a second operator:
// alice makes the requests, carol decides them.
type groupApprovalRig struct {
	*rolesRig
	alice, carol *person
	c            *Cluster
	sim          *sim.Cluster
}

func newGroupApprovalRig(t *testing.T) *groupApprovalRig {
	t.Helper()
	dir := ldaptest.Start(t)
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
clusters:
  - id: g
    sim: gestes
    actions: {enabled: true, approval: [offsets]}
    access: {operator_groups: ["%s", "%s"], reader_groups: ["%s"]}
`, dir.URL, filepath.ToSlash(dir.CAFile), ldaptest.ServiceDN, ldaptest.ServicePass, ldaptest.PeopleBase, ldaptest.GroupBase, ldaptest.ReaderGroupDN,
		ldaptest.OperatorGroupDN, ldaptest.UnusedGroupDN, ldaptest.ReaderGroupDN))
	c, _ := r.reg.Get("g")
	sc, ok := c.src.(*sim.Cluster)
	if !ok {
		t.Fatal("the preset is not a simulated cluster")
	}
	gr := &groupApprovalRig{rolesRig: r, alice: r.must("alice", ldaptest.AlicePassword), carol: r.must("carol", ldaptest.CarolPassword), c: c, sim: sc}
	for i := 0; i < 6; i++ {
		if i%2 == 0 {
			c.coll.CollectTopology(t.Context())
		}
		c.coll.CollectOffsets(t.Context())
		r.clk.Advance(15 * time.Second)
	}
	return gr
}

func (r *groupApprovalRig) commits(group string) map[string]map[int32]int64 {
	r.t.Helper()
	s, err := r.c.src.Offsets(r.t.Context(), []string{}, []string{group})
	if err != nil {
		r.t.Fatal(err)
	}
	return s.Commits[group]
}

func (r *groupApprovalRig) members(group string) []source.Member {
	r.t.Helper()
	topo, err := r.c.src.Topology(r.t.Context())
	if err != nil {
		r.t.Fatal(err)
	}
	if g := topo.Group(group); g != nil {
		return g.Members
	}
	return nil
}

func (r *groupApprovalRig) static(group string) source.Member {
	r.t.Helper()
	for _, m := range r.members(group) {
		if m.InstanceID != "" {
			return m
		}
	}
	r.t.Fatalf("%s has no static member", group)
	return source.Member{}
}

// request submits a gesture as alice and returns the request it became (202).
func (r *groupApprovalRig) request(body actionBody) approvalOut {
	r.t.Helper()
	status, out := r.alice.do("POST", "/api/v1/clusters/g/actions/plan", body)
	if status != 200 {
		r.t.Fatalf("plan %s: %d %s", body.Kind, status, out)
	}
	var p planIn
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		r.t.Fatal(err)
	}
	if len(p.Blockers) != 0 {
		r.t.Fatalf("plan %s blocked: %+v", body.Kind, p.Blockers)
	}
	status, out = r.alice.do("POST", "/api/v1/clusters/g/actions/execute", struct {
		actionBody
		Fingerprint string `json:"fingerprint"`
		Confirm     string `json:"confirm,omitempty"`
	}{body, p.Fingerprint, p.Confirm})
	if status != 202 {
		r.t.Fatalf("submit %s: %d %s", body.Kind, status, out)
	}
	var got struct {
		Approval approvalOut `json:"approval"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.Approval.ID == 0 {
		r.t.Fatalf("answer: %s %v", out, err)
	}
	return got.Approval
}

// approve is the approval of carol, with the fingerprint of the preview of now that she sees and what she types; it gives what the
// preview of now showed too.
func (r *groupApprovalRig) approve(id int64, confirm string) (int, string, detailIn) {
	r.t.Helper()
	status, out := r.carol.do("GET", fmt.Sprintf("/api/v1/clusters/g/approvals/%d", id), nil)
	if status != 200 {
		r.t.Fatalf("detail: %d %s", status, out)
	}
	var d detailIn
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		r.t.Fatal(err)
	}
	fp := ""
	if d.PreviewNow != nil {
		fp = d.PreviewNow.Fingerprint
	}
	status, out = r.carol.do("POST", approvalPath("g", id, "approve"), map[string]string{"fingerprint": fp, "confirm": confirm})
	return status, out, d
}

func (r *groupApprovalRig) audits(action string) []store.AuditEntry {
	r.t.Helper()
	entries, err := r.st.Audits(r.t.Context(), 100, 0)
	if err != nil {
		r.t.Fatal(err)
	}
	var out []store.AuditEntry
	for _, e := range entries {
		if e.Action == action {
			out = append(out, e)
		}
	}
	return out
}

func (r *groupApprovalRig) pending(id int64) bool {
	r.t.Helper()
	a, err := r.st.Approval(r.t.Context(), "g", id)
	if err != nil {
		r.t.Fatal(err)
	}
	return a.State == store.ApprovalPending
}

// The deletion of a group waits for a second operator, who types the name; once approved it runs through the entry that precedes the
// writing, which the approval completes: the group is gone, its positions are in the journal as the preview of now listed them, and
// the entry is under the approver with who asked.
func TestApprovingTheDeletionOfAGroup(t *testing.T) {
	r := newGroupApprovalRig(t)
	held := r.commits("legacy-reporting")
	if len(held) == 0 {
		t.Fatal("the group holds no position")
	}
	req := r.request(actionBody{Kind: actGroupDelete, Group: "legacy-reporting"})
	if req.Kind != actGroupDelete || req.Author != "alice" || !req.Destructive {
		t.Errorf("request: %+v", req)
	}
	if len(r.commits("legacy-reporting")) == 0 || len(r.audits("action.group.delete")) != 0 || len(r.audits("action.started.group.delete")) != 0 {
		t.Fatal("the request ran, or wrote its entry, before the approval")
	}
	// Alice does not decide her own request; a name that is not the group is refused before anything runs.
	if status, _ := r.alice.do("POST", approvalPath("g", req.ID, "approve"), map[string]string{"fingerprint": "x", "confirm": "legacy-reporting"}); status != 403 {
		t.Errorf("the author decides: %d", status)
	}
	if status, out, _ := r.approve(req.ID, "not-the-name"); status != 400 || len(r.audits("action.started.group.delete")) != 0 || !r.pending(req.ID) {
		t.Errorf("a wrong name: %d %s", status, out)
	}
	status, out, seen := r.approve(req.ID, "legacy-reporting")
	if status != 200 {
		t.Fatalf("approve: %d %s", status, out)
	}
	if len(r.commits("legacy-reporting")) != 0 {
		t.Error("the group still holds positions")
	}
	if r.pending(req.ID) {
		t.Error("the request is still pending")
	}
	// The preview of now said what was erased; the journal keeps exactly that, under the approver, in one entry (the "started" one completed).
	done := r.audits("action.group.delete")
	if len(done) != 1 || done[0].Actor != "carol" || len(r.audits("action.started.group.delete")) != 0 || len(r.audits("action.failed.group.delete")) != 0 {
		t.Fatalf("journal: %+v", done)
	}
	var d struct {
		State       string `json:"state"`
		RequestedBy string `json:"requested_by"`
		Changes     []struct {
			Topic     string `json:"topic"`
			Partition int32  `json:"partition"`
			Old       int64  `json:"old"`
		} `json:"changes"`
	}
	if err := json.Unmarshal(done[0].Details, &d); err != nil || d.State != "done" || d.RequestedBy != "alice" {
		t.Fatalf("details: %s %v", done[0].Details, err)
	}
	if seen.PreviewNow == nil || len(d.Changes) != len(seen.PreviewNow.Changes) || len(d.Changes) == 0 {
		t.Fatalf("the journal holds %d positions, the preview of now %+v", len(d.Changes), seen.PreviewNow)
	}
	for _, ch := range d.Changes {
		if held[ch.Topic][ch.Partition] != ch.Old {
			t.Errorf("%s/%d: journal %d, the group held %d", ch.Topic, ch.Partition, ch.Old, held[ch.Topic][ch.Partition])
		}
	}
}

// The removal of a static member waits too; approved, the member leaves, the partitions it frees are those of the preview of now, the
// positions stay, and the entry is under the approver.
func TestApprovingTheRemovalOfAMember(t *testing.T) {
	r := newGroupApprovalRig(t)
	m := r.static("invoices-static")
	held := r.commits("invoices-static")
	req := r.request(actionBody{Kind: actGroupRemoveMember, Group: "invoices-static", Member: m.ID, Instance: m.InstanceID})
	if len(r.members("invoices-static")) != 2 || len(r.audits("action.group.remove_member")) != 0 {
		t.Fatal("the request ran before the approval")
	}
	status, out, seen := r.approve(req.ID, "")
	if status != 200 {
		t.Fatalf("approve: %d %s", status, out)
	}
	var view memberRemoveView
	if seen.PreviewNow == nil || json.Unmarshal(seen.PreviewNow.After, &view) != nil || view.Member.ID != m.ID {
		t.Fatalf("the preview of now: %+v", seen.PreviewNow)
	}
	left := r.members("invoices-static")
	if len(left) != 1 || left[0].ID != view.Stays[0].ID || len(left[0].Assigned["orders.retry"]) != 6 {
		t.Errorf("after the removal: %+v, the preview said %+v stays", left, view.Stays)
	}
	if got := r.commits("invoices-static"); !equalCommits(got, held) {
		t.Errorf("positions moved: %v then %v", held, got)
	}
	if done := r.audits("action.group.remove_member"); len(done) != 1 || done[0].Actor != "carol" {
		t.Errorf("journal: %+v", done)
	}
}

// A new group waits as well, and appears at the positions of the preview only once approved; the group of origin is not touched.
func TestApprovingANewGroup(t *testing.T) {
	r := newGroupApprovalRig(t)
	src := r.commits("billing-sink")
	body := actionBody{Kind: actOffsetsReset, Group: "billing-sink-copy", Fresh: true, Topics: []string{"orders.retry"}, To: "positions", Source: "billing-sink",
		Positions: []positionIn{{"orders.retry", 0, 3}, {"orders.retry", 5, 7}}}
	req := r.request(body)
	if len(r.commits("billing-sink-copy")) != 0 {
		t.Fatal("the group exists before the approval")
	}
	status, out, seen := r.approve(req.ID, "")
	if status != 200 {
		t.Fatalf("approve: %d %s", status, out)
	}
	got := r.commits("billing-sink-copy")["orders.retry"]
	if seen.PreviewNow == nil || len(seen.PreviewNow.Changes) != 2 || len(got) != 2 {
		t.Fatalf("written %v, the preview of now %+v", got, seen.PreviewNow)
	}
	for _, ch := range seen.PreviewNow.Changes {
		if got[ch.Partition] != ch.New {
			t.Errorf("partition %d: written %d, the preview said %d", ch.Partition, got[ch.Partition], ch.New)
		}
	}
	if after := r.commits("billing-sink"); !equalCommits(after, src) {
		t.Errorf("the group of origin moved: %v then %v", src, after)
	}
	if done := r.audits("action.offsets.reset"); len(done) != 1 || done[0].Actor != "carol" || !strings.Contains(string(done[0].Details), "billing-sink-copy") {
		t.Errorf("journal: %+v", done)
	}
}

// A member that came back under another identifier since the request was made: approving it is refused, 409 and not 502, the request
// stays pending (it was not consumed by a write that Kafka would have refused), and nothing is removed nor journalled.
func TestApprovingTheRemovalOfAMemberThatCameBackIsRefused(t *testing.T) {
	r := newGroupApprovalRig(t)
	m := r.static("invoices-static")
	req := r.request(actionBody{Kind: actGroupRemoveMember, Group: "invoices-static", Member: m.ID, Instance: m.InstanceID})
	if err := r.sim.SetGroupMembers("invoices-static", 2); err != nil { // a rebalance: new identifiers, the instance stays
		t.Fatal(err)
	}
	if now := r.static("invoices-static"); now.ID == m.ID {
		t.Fatalf("the member did not come back under another identifier: %+v", now)
	}
	status, out, _ := r.approve(req.ID, "")
	if status != 409 || !strings.Contains(out, "member_unknown") {
		t.Errorf("approving a member that came back: %d %s", status, out)
	}
	if !r.pending(req.ID) {
		t.Error("the request was consumed")
	}
	if len(r.members("invoices-static")) != 2 || len(r.audits("action.group.remove_member")) != 0 || len(r.audits("action.failed.group.remove_member")) != 0 {
		t.Error("something was written or journalled")
	}
}
