package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/store"
)

// approvalRig serves two simulated clusters behind the test directory. alice and carol
// operate both, bob reads them.
//
//	a   approval: [destructive]
//	b   approval: [topics, messages, security]
//	c   approval: [placement]
type approvalRig struct {
	*rolesRig
	alice, carol, bob *person
}

func newApprovalRig(t *testing.T) *approvalRig { return newApprovalRigOf(t, "") }

// newApprovalRigOf is the rig with more at the top of the configuration (the masking, say).
func newApprovalRigOf(t *testing.T, top string) *approvalRig {
	t.Helper()
	dir := ldaptest.Start(t)
	cluster := func(id, approval, extra string) string {
		return fmt.Sprintf(`
  - id: %s
    sim: small
    actions: {enabled: true, approval: %s%s}
    access: {operator_groups: ["%s", "%s"], reader_groups: ["%s"]}`, id, approval, extra, ldaptest.OperatorGroupDN, ldaptest.UnusedGroupDN, ldaptest.ReaderGroupDN)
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
%s
clusters:%s%s%s
`, dir.URL, filepath.ToSlash(dir.CAFile), ldaptest.ServiceDN, ldaptest.ServicePass, ldaptest.PeopleBase, ldaptest.GroupBase, ldaptest.ReaderGroupDN, top,
		cluster("a", "[destructive]", ""), cluster("b", "[topics, messages, security]", ", security: true, produce: true"), cluster("c", "[placement]", "")))
	return &approvalRig{rolesRig: r, alice: r.must("alice", ldaptest.AlicePassword), carol: r.must("carol", ldaptest.CarolPassword), bob: r.must("bob", ldaptest.BobPassword)}
}

// submit previews an action as who and executes it with what the preview says; reason may be empty.
func (r *approvalRig) submit(who *person, cluster string, body actionBody, reason string) (int, string) {
	r.t.Helper()
	status, out := who.do("POST", "/api/v1/clusters/"+cluster+"/actions/plan", body)
	if status != 200 {
		r.t.Fatalf("plan %s: %d %s", body.Kind, status, out)
	}
	var p planIn
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		r.t.Fatal(err)
	}
	return who.do("POST", "/api/v1/clusters/"+cluster+"/actions/execute", struct {
		actionBody
		Fingerprint string `json:"fingerprint"`
		Confirm     string `json:"confirm,omitempty"`
		Reason      string `json:"reason,omitempty"`
	}{body, p.Fingerprint, p.Confirm, reason})
}

// accepted is submit for an action that must become a request.
func (r *approvalRig) accepted(who *person, cluster string, body actionBody, reason string) approvalOut {
	r.t.Helper()
	status, out := r.submit(who, cluster, body, reason)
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

func (r *approvalRig) topicExists(cluster, name string) bool {
	r.t.Helper()
	c, _ := r.reg.Get(cluster)
	topo, err := c.src.Topology(r.t.Context())
	if err != nil {
		r.t.Fatal(err)
	}
	return topo.Topic(name) != nil
}

// detailIn is approvalDetail as a client reads it.
type detailIn struct {
	approvalOut
	PreviewNow *struct {
		planIn
		Error *previewError `json:"error"`
	} `json:"preview_now"`
	CanApprove bool `json:"can_approve"`
}

func (r *approvalRig) detail(who *person, cluster string, id int64) detailIn {
	r.t.Helper()
	status, out := who.do("GET", fmt.Sprintf("/api/v1/clusters/%s/approvals/%d", cluster, id), nil)
	if status != 200 {
		r.t.Fatalf("detail %d: %d %s", id, status, out)
	}
	var d detailIn
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		r.t.Fatal(err)
	}
	return d
}

func (r *approvalRig) list(who *person, cluster, query string) ([]approvalOut, map[string]int) {
	r.t.Helper()
	status, out := who.do("GET", "/api/v1/clusters/"+cluster+"/approvals"+query, nil)
	if status != 200 {
		r.t.Fatalf("list %s: %d %s", query, status, out)
	}
	var got struct {
		Items  []approvalOut  `json:"items"`
		Counts map[string]int `json:"counts"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		r.t.Fatal(err)
	}
	return got.Items, got.Counts
}

func (r *approvalRig) summary(who *person, cluster string) Summary {
	r.t.Helper()
	_, out := who.do("GET", "/api/v1/clusters", nil)
	var list struct {
		Items []Summary `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		r.t.Fatal(err)
	}
	for _, s := range list.Items {
		if s.ID == cluster {
			return s
		}
	}
	r.t.Fatalf("no cluster %s for the caller", cluster)
	return Summary{}
}

var deleteOrders = actionBody{Kind: actTopicDelete, Topic: "orders"}

func TestApprovalHoldsADestructiveAction(t *testing.T) {
	r := newApprovalRig(t)
	got := r.accepted(r.alice, "a", deleteOrders, "Replaced by orders.v2")
	if got.State != store.ApprovalPending || got.Author != "alice" || got.Kind != actTopicDelete || got.Target != "orders" || !got.Destructive || got.Reason != "Replaced by orders.v2" || got.CanDecide {
		t.Errorf("request: %+v", got)
	}
	if got.Expires-got.Created != (24 * time.Hour).Milliseconds() {
		t.Errorf("expires %d after %d", got.Expires, got.Created)
	}
	if !r.topicExists("a", "orders") {
		t.Fatal("the topic was deleted: the request ran")
	}
	row, err := r.st.Approval(t.Context(), "a", got.ID)
	if err != nil || row.State != store.ApprovalPending || row.Confirm != "orders" || !strings.Contains(string(row.Request), `"topic.delete"`) || !strings.Contains(string(row.Preview), `"fingerprint"`) {
		t.Errorf("stored: %+v %v", row, err)
	}
	entries, _ := r.st.Audits(t.Context(), 1, 0)
	if len(entries) != 1 || entries[0].Action != "approval.request" || entries[0].Actor != "alice" || entries[0].Target != "a/orders" ||
		!strings.Contains(string(entries[0].Details), `"kind":"topic.delete"`) || !strings.Contains(string(entries[0].Details), "Replaced by orders.v2") {
		t.Errorf("audit: %+v", entries)
	}

	// The checks that exist stay before the request: nothing is kept for a wrong name, a stale preview, a bad reason.
	status, out := r.alice.do("POST", "/api/v1/clusters/a/actions/execute", map[string]any{"kind": actTopicDelete, "topic": "orders", "fingerprint": "stale", "confirm": "orders"})
	if status != 409 || !strings.Contains(out, "plan_stale") {
		t.Errorf("stale: %d %s", status, out)
	}
	status, out = r.alice.do("POST", "/api/v1/clusters/a/actions/execute", map[string]any{"kind": actTopicDelete, "topic": "nope", "fingerprint": "x", "confirm": "nope"})
	if status != 404 {
		t.Errorf("unknown topic: %d %s", status, out)
	}
	if status, out := r.submit(r.alice, "a", deleteOrders, strings.Repeat("é", 201)); status != 400 {
		t.Errorf("long reason: %d %s", status, out)
	}
	if status, out := r.submit(r.alice, "a", deleteOrders, "two\nlines"); status != 400 {
		t.Errorf("two lines: %d %s", status, out)
	}
	if status, out := r.submit(r.alice, "a", deleteOrders, strings.Repeat("é", 200)); status != 202 {
		t.Errorf("200 characters: %d %s", status, out)
	}
	if rows, _ := r.st.Approvals(t.Context(), "a", "", 0, 0); len(rows) != 2 {
		t.Errorf("%d requests, want the first and the one of 200 characters", len(rows))
	}
}

func TestApprovalFollowsTheFamilies(t *testing.T) {
	r := newApprovalRig(t)
	// Cluster a lists destructive only: a creation runs at once, even with a reason.
	create := actionBody{Kind: actTopicCreate, Topic: "fresh", Partitions: 1, Replication: 1}
	if status, out := r.submit(r.alice, "a", create, "ignored"); status != 200 {
		t.Fatalf("create on a: %d %s", status, out)
	}
	if !r.topicExists("a", "fresh") {
		t.Error("the creation did not run")
	}
	if rows, _ := r.st.Approvals(t.Context(), "a", "", 0, 0); len(rows) != 0 {
		t.Errorf("a request for an action that ran: %+v", rows)
	}
	// Cluster b lists topics: the creation waits, the deletion too (it is a topic action).
	got := r.accepted(r.alice, "b", create, "")
	if got.Kind != actTopicCreate || got.Destructive || got.Reason != "" || r.topicExists("b", "fresh") {
		t.Errorf("create on b: %+v", got)
	}
	// A group of another family still runs.
	if status, out := r.submit(r.alice, "b", actionBody{Kind: actOffsetsReset, Group: "analytics", To: "latest"}, ""); status != 200 {
		t.Errorf("offsets on b: %d %s", status, out)
	}
}

// The content of a message is kept for the approval; the list of the requests never gives it, the detail of
// a request that waits gives it to its author and to its approvers only (preview of now), and it is gone with the wait.
func TestApprovalOfAMessage(t *testing.T) {
	r := newApprovalRig(t)
	produce := actionBody{Kind: actProduce, Topic: "orders", Key: "k-1", Value: `{"secret":"s3cr3t-value"}`, Headers: map[string]string{"h": "h3ader-value"}}
	got := r.accepted(r.alice, "b", produce, "")
	row, _ := r.st.Approval(t.Context(), "b", got.ID)
	if !strings.Contains(string(row.Request), "s3cr3t-value") {
		t.Fatalf("the request lost the message: %s", row.Request)
	}
	for _, who := range []*person{r.alice, r.carol} {
		_, list := who.do("GET", "/api/v1/clusters/b/approvals?state=all", nil)
		_, detail := who.do("GET", fmt.Sprintf("/api/v1/clusters/b/approvals/%d", got.ID), nil)
		if strings.Contains(list, "s3cr3t-value") || strings.Contains(list, "h3ader-value") || strings.Contains(list, `"request"`) {
			t.Errorf("the list gives the content: %s", list)
		}
		// The detail has it once each, in the content of the preview of now; the request as it is kept is not sent.
		if strings.Count(detail, "s3cr3t-value") != 1 || strings.Count(detail, "h3ader-value") != 1 || strings.Contains(detail, `"request"`) {
			t.Errorf("the detail: %s", detail)
		}
	}
	if strings.Contains(string(row.Preview), "s3cr3t-value") || strings.Contains(string(row.Preview), "h3ader-value") {
		t.Errorf("the preview that the request keeps holds the content: %s", row.Preview)
	}
	if seen := r.get(t, r.carol, "/api/v1/clusters/b/approvals/"+fmt.Sprint(got.ID)); !strings.Contains(seen, `"sha256"`) || !strings.Contains(seen, `"size"`) {
		t.Error("the preview of a message on a topic that no rule masks says its size and its digest (26-X2)")
	}
	if status, out := r.alice.do("POST", fmt.Sprintf("/api/v1/clusters/b/approvals/%d/withdraw", got.ID), struct{}{}); status != 200 {
		t.Fatalf("withdraw: %d %s", status, out)
	}
	if row, _ := r.st.Approval(t.Context(), "b", got.ID); string(row.Request) != "{}" {
		t.Errorf("the content stayed after the wait: %s", row.Request)
	}
	for _, who := range []*person{r.alice, r.carol} {
		if detail := r.get(t, who, "/api/v1/clusters/b/approvals/"+fmt.Sprint(got.ID)); strings.Contains(detail, "s3cr3t-value") || strings.Contains(detail, "h3ader-value") {
			t.Errorf("the detail of a request withdrawn gives the content: %s", detail)
		}
	}
}

func (r *approvalRig) get(t *testing.T, who *person, path string) string {
	t.Helper()
	_, out := who.do("GET", path, nil)
	return out
}

func TestApprovalRoutesAreForOperators(t *testing.T) {
	r := newApprovalRig(t)
	got := r.accepted(r.alice, "a", deleteOrders, "")
	for _, c := range [][2]string{
		{"GET", "/api/v1/clusters/a/approvals"},
		{"GET", fmt.Sprintf("/api/v1/clusters/a/approvals/%d", got.ID)},
		{"POST", fmt.Sprintf("/api/v1/clusters/a/approvals/%d/withdraw", got.ID)},
	} {
		var body any // a POST without a body is refused before any role
		if c[0] == "POST" {
			body = struct{}{}
		}
		if status, out := r.bob.do(c[0], c[1], body); status != 403 {
			t.Errorf("a reader on %s %s: %d %s", c[0], c[1], status, out)
		}
	}
	if row, _ := r.st.Approval(t.Context(), "a", got.ID); row.State != store.ApprovalPending {
		t.Errorf("a reader changed the request: %+v", row)
	}
	// The execution itself is refused to a reader before any request.
	if status, _ := r.bob.do("POST", "/api/v1/clusters/a/actions/execute", deleteOrders); status != 403 {
		t.Errorf("execute as a reader: %d", status)
	}
	// A request of one cluster is not read through another.
	if status, _ := r.alice.do("GET", fmt.Sprintf("/api/v1/clusters/b/approvals/%d", got.ID), nil); status != 404 {
		t.Errorf("another cluster: %d", status)
	}
	if status, _ := r.alice.do("GET", "/api/v1/clusters/a/approvals/zero", nil); status != 400 {
		t.Errorf("not a number: %d", status)
	}
	if status, _ := r.alice.do("GET", "/api/v1/clusters/a/approvals/999", nil); status != 404 {
		t.Errorf("unknown request: %d", status)
	}
}

func TestApprovalListAndDetail(t *testing.T) {
	r := newApprovalRig(t)
	first := r.accepted(r.alice, "a", deleteOrders, "one")
	r.accepted(r.carol, "a", actionBody{Kind: actTopicDelete, Topic: "payments"}, "two")

	items, counts := r.list(r.carol, "a", "")
	if len(items) != 2 || items[0].Target != "payments" || items[1].ID != first.ID || counts["pending"] != 2 {
		t.Fatalf("carol's list: %+v %v", items, counts)
	}
	if items[0].CanDecide || !items[1].CanDecide {
		t.Errorf("can_decide: her own %v, the other's %v", items[0].CanDecide, items[1].CanDecide)
	}
	if items[0].Preview != nil {
		t.Errorf("the list carries previews")
	}
	if items, _ := r.list(r.alice, "a", "?state=all&limit=1"); len(items) != 1 || items[0].Target != "payments" || !items[0].CanDecide {
		t.Errorf("a page of one: %+v", items)
	}
	if items, _ := r.list(r.alice, "a", "?state=executed"); len(items) != 0 {
		t.Errorf("executed: %+v", items)
	}
	if status, _ := r.alice.do("GET", "/api/v1/clusters/a/approvals?state=bogus", nil); status != 400 {
		t.Errorf("bogus state: %d", status)
	}
	// The other cluster has none of them.
	if items, counts := r.list(r.alice, "b", "?state=all"); len(items) != 0 || len(counts) != 0 {
		t.Errorf("cluster b: %+v %v", items, counts)
	}

	// What the front reads of the cluster: the families, and the requests that she can decide.
	if s := r.summary(r.carol, "a"); len(s.Approval) != 1 || s.Approval[0] != "destructive" || s.PendingApprovals != 1 {
		t.Errorf("summary of carol: %+v", s)
	}
	if s := r.summary(r.alice, "a"); s.PendingApprovals != 1 {
		t.Errorf("summary of alice: %+v", s)
	}
	if s := r.summary(r.bob, "a"); s.PendingApprovals != 0 || len(s.Approval) != 1 {
		t.Errorf("summary of bob: %+v", s)
	}

	d := r.detail(r.carol, "a", first.ID)
	if d.Author != "alice" || d.Reason != "one" || !d.CanDecide || !d.CanApprove || d.PreviewNow == nil || d.PreviewNow.Error != nil ||
		d.PreviewNow.Fingerprint == "" || d.PreviewNow.Target != "orders" || len(d.PreviewNow.Blockers) != 0 || len(d.Preview) == 0 {
		t.Errorf("detail: %+v now %+v", d, d.PreviewNow)
	}
	if d.PreviewNow != nil {
		var asked planIn
		if err := json.Unmarshal(d.Preview, &asked); err != nil || asked.Fingerprint != d.PreviewNow.Fingerprint {
			t.Errorf("the preview of the request and the one of now, same cluster state: %+v %v", asked, err)
		}
	}
	// The author reads it, and cannot approve it.
	if d := r.detail(r.alice, "a", first.ID); d.CanDecide || d.CanApprove || d.PreviewNow == nil {
		t.Errorf("detail for the author: %+v", d)
	}
}

func TestApprovalOfATopicGoneMeanwhile(t *testing.T) {
	r := newApprovalRig(t)
	got := r.accepted(r.alice, "a", deleteOrders, "")
	c, _ := r.reg.Get("a")
	if err := c.src.TopicDelete(t.Context(), "orders"); err != nil {
		t.Fatal(err)
	}
	d := r.detail(r.carol, "a", got.ID)
	if d.CanApprove || d.PreviewNow == nil || d.PreviewNow.Error == nil || d.PreviewNow.Error.Code != "not_found" || d.State != store.ApprovalPending {
		t.Errorf("detail: %+v now %+v", d, d.PreviewNow)
	}
	// A preview that computes and is blocked forbids the approval too: the topic asked for exists now.
	create := actionBody{Kind: actTopicCreate, Topic: "fresh", Partitions: 1, Replication: 1}
	asked := r.accepted(r.alice, "b", create, "")
	b, _ := r.reg.Get("b")
	if err := b.src.TopicCreate(t.Context(), "fresh", 1, 1, nil); err != nil {
		t.Fatal(err)
	}
	d = r.detail(r.carol, "b", asked.ID)
	if d.CanApprove || d.PreviewNow == nil || d.PreviewNow.Error != nil || !d.PreviewNow.blockedBy("topic_exists") || !d.CanDecide {
		t.Errorf("blocked: %+v now %+v", d, d.PreviewNow)
	}
}

func TestApprovalWithdrawal(t *testing.T) {
	r := newApprovalRig(t)
	mine := r.accepted(r.alice, "a", deleteOrders, "")
	path := func(id int64) string { return fmt.Sprintf("/api/v1/clusters/a/approvals/%d/withdraw", id) }

	// Another operator does not withdraw it: they decide it (5b).
	if status, out := r.carol.do("POST", path(mine.ID), struct{}{}); status != 403 {
		t.Fatalf("withdrawn by another: %d %s", status, out)
	}
	if row, _ := r.st.Approval(t.Context(), "a", mine.ID); row.State != store.ApprovalPending {
		t.Fatalf("state %s", row.State)
	}
	status, out := r.alice.do("POST", path(mine.ID), struct{}{})
	var got struct {
		Approval approvalOut `json:"approval"`
	}
	if json.Unmarshal([]byte(out), &got); status != 200 || got.Approval.State != store.ApprovalWithdrawn || got.Approval.DecidedBy != "alice" || got.Approval.Decided == 0 || got.Approval.CanDecide {
		t.Fatalf("withdraw: %d %s", status, out)
	}
	if !r.topicExists("a", "orders") {
		t.Error("a withdrawal ran the action")
	}
	entries, _ := r.st.Audits(t.Context(), 1, 0)
	if len(entries) != 1 || entries[0].Action != "approval.withdraw" || entries[0].Actor != "alice" || entries[0].Target != "a/orders" {
		t.Errorf("audit: %+v", entries)
	}
	// Decided once.
	if status, out := r.alice.do("POST", path(mine.ID), struct{}{}); status != 409 || !strings.Contains(out, "approval_decided") {
		t.Errorf("second withdrawal: %d %s", status, out)
	}
	if items, counts := r.list(r.carol, "a", "?state=withdrawn"); len(items) != 1 || counts["withdrawn"] != 1 || counts["pending"] != 0 {
		t.Errorf("withdrawn: %+v %v", items, counts)
	}
	if d := r.detail(r.carol, "a", mine.ID); d.PreviewNow != nil || d.CanApprove || d.CanDecide {
		t.Errorf("a withdrawn request is not decided: %+v", d)
	}
	if s := r.summary(r.carol, "a"); s.PendingApprovals != 0 {
		t.Errorf("pending after the withdrawal: %d", s.PendingApprovals)
	}
}

func TestApprovalExpires(t *testing.T) {
	r := newApprovalRig(t)
	got := r.accepted(r.alice, "a", deleteOrders, "")
	r.clk.Advance(23 * time.Hour)
	if d := r.detail(r.must("carol", ldaptest.CarolPassword), "a", got.ID); d.State != store.ApprovalPending {
		t.Fatalf("after 23 h: %s", d.State)
	}
	r.clk.Advance(time.Hour + time.Second)
	// The sessions are those of a day before: log in again.
	alice, carol := r.must("alice", ldaptest.AlicePassword), r.must("carol", ldaptest.CarolPassword)
	d := r.detail(carol, "a", got.ID)
	if d.State != store.ApprovalExpired || d.CanDecide || d.CanApprove || d.PreviewNow != nil {
		t.Errorf("after 24 h: %+v", d)
	}
	if items, counts := r.list(carol, "a", ""); len(items) != 0 || counts["expired"] != 1 || counts["pending"] != 0 {
		t.Errorf("pending list: %+v %v", items, counts)
	}
	if items, _ := r.list(carol, "a", "?state=expired"); len(items) != 1 || items[0].State != store.ApprovalExpired {
		t.Errorf("expired list: %+v", items)
	}
	if status, out := alice.do("POST", fmt.Sprintf("/api/v1/clusters/a/approvals/%d/withdraw", got.ID), struct{}{}); status != 409 || !strings.Contains(out, "approval_decided") {
		t.Errorf("withdraw an expired request: %d %s", status, out)
	}
	if s := r.summary(carol, "a"); s.PendingApprovals != 0 {
		t.Errorf("pending after the expiry: %d", s.PendingApprovals)
	}
	// Reading wrote nothing: the sweep of 5b does.
	if row, _ := r.st.Approval(t.Context(), "a", got.ID); row.Decided != 0 {
		t.Errorf("a read decided the request: %+v", row)
	}
}

// A purge up to the positions of a group, asked on a cluster that wants an approval: the topic goes on writing, the group with it,
// and the approval runs it (the plan holds for the topic and the positions, not for where the log ends: no plan_stale).
func TestApprovalOfAPurgeUpToTheLatestPositionsOfAGroupRuns(t *testing.T) {
	r := newApprovalRig(t)
	c, _ := r.reg.Get("a")
	snap := c.coll.Latest()
	if snap.Offsets == nil {
		t.Skip("no offsets read yet")
	}
	var pos []positionIn
	for id, at := range snap.Offsets.Commits["analytics"]["orders"] {
		pos = append(pos, positionIn{Topic: "orders", Partition: id, Offset: at})
	}
	if len(pos) == 0 {
		t.Skip("analytics has no position on orders")
	}
	body := actionBody{Kind: actTopicPurge, Topic: "orders", To: purgeToPositions, Group: "analytics", Positions: pos}
	before, err := c.src.Offsets(context.Background(), []string{"orders"}, []string{})
	if err != nil {
		t.Fatal(err)
	}
	req := r.accepted(r.alice, "a", body, "what analytics has read")
	r.clk.Advance(30 * time.Second)
	c.coll.CollectOffsets(context.Background())
	status, out := r.approve(r.carol, "a", req.ID, "orders")
	if status != 200 {
		t.Fatalf("approve: %d %s", status, out)
	}
	if got := r.state("a", req.ID); got.State != store.ApprovalExecuted {
		t.Fatalf("state %q (%s), want %q", got.State, got.Result, store.ApprovalExecuted)
	}
	// The log starts where the group had read: at the position it had, or past it when the group went on reading.
	after, err := c.src.Offsets(context.Background(), []string{"orders"}, []string{})
	if err != nil {
		t.Fatal(err)
	}
	moved := 0
	for _, p := range pos {
		if after.Start["orders"][p.Partition] < p.Offset {
			t.Errorf("partition %d: the log starts at %d, under the position %d", p.Partition, after.Start["orders"][p.Partition], p.Offset)
		}
		if after.Start["orders"][p.Partition] > before.Start["orders"][p.Partition] {
			moved++
		}
	}
	if moved == 0 {
		t.Errorf("no start of the log was moved: %v then %v", before.Start["orders"], after.Start["orders"])
	}
}

func TestPlanMovedIgnoresTheSizeOfATopicToDelete(t *testing.T) {
	kept := json.RawMessage(`{"fingerprint":"f","before":{"partitions":3,"bytes":10,"messages":4,"readers":[]}}`)
	now := func(partitions int, readers ...string) *previewNow {
		return &previewNow{planOut: &planOut{Fingerprint: "f", Before: map[string]any{"partitions": partitions, "bytes": 99, "messages": 40, "readers": append([]string{}, readers...)}}}
	}
	for _, tc := range []struct {
		name string
		kind string
		now  *previewNow
		want bool
	}{
		{"only the size grew", actTopicDelete, now(3), false},
		{"a reader came", actTopicDelete, now(3, "g"), true},
		{"a partition came", actTopicDelete, now(4), true},
		{"the size counts for another kind", actTopicPurge, now(3), true},
	} {
		if got := planMoved(tc.kind, kept, tc.now); got == nil || *got != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
	if got := planMoved(actTopicDelete, json.RawMessage(`{"before":{}}`), now(3)); got != nil {
		t.Errorf("no fingerprint kept: %v", *got)
	}
	if got := planMoved(actTopicDelete, kept, &previewNow{}); got != nil {
		t.Errorf("no preview of now: %v", *got)
	}
}

func TestPlanMovedOfAReplayWhoseLogGrew(t *testing.T) {
	r := newCrossRig(t, crossOpts{bActions: ", approval: [messages]"})
	fill(t, r.fa, "t", 3, 4)
	body := replayBody("t-in", "b")
	p, _ := r.planned(r.olga, "a", body)
	status, out := r.execute(r.olga, "a", body, p)
	var made struct {
		Approval approvalOut `json:"approval"`
	}
	if status != 202 || json.Unmarshal([]byte(out), &made) != nil {
		t.Fatalf("execute: %d %s", status, out)
	}
	moved := func() (bool, string) {
		status, out := r.rita.do("GET", fmt.Sprintf("/api/v1/clusters/a/approvals/%d", made.Approval.ID), nil)
		var d struct {
			PlanMoved *bool `json:"plan_moved"`
		}
		if status != 200 || json.Unmarshal([]byte(out), &d) != nil || d.PlanMoved == nil {
			t.Fatalf("detail: %d %s", status, out)
		}
		return *d.PlanMoved, out
	}
	if got, out := moved(); got {
		t.Errorf("nothing changed: %s", out)
	}
	fill(t, r.fa, "t", 3, 4)
	if got, out := moved(); !got {
		t.Errorf("the log grew: %s", out)
	}
}

func (r *approvalRig) checks(who *person, cluster string) map[int64]string {
	r.t.Helper()
	var got struct {
		Items []approvalCheck `json:"items"`
	}
	if err := json.Unmarshal([]byte(r.get(r.t, who, "/api/v1/clusters/"+cluster+"/approvals?check=1")), &got); err != nil {
		r.t.Fatal(err)
	}
	out := map[int64]string{}
	for _, it := range got.Items {
		out[it.ID] = it.Check
	}
	return out
}

// Beyond one page of the list, the requests that expire first are read again like the others.
func TestApprovalCheckReadsBeyondOnePage(t *testing.T) {
	r := newApprovalRig(t)
	first := r.accepted(r.alice, "a", deleteOrders, "")
	row, err := r.st.Approval(t.Context(), "a", first.ID)
	if err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Second)
	for range store.MaxApprovalPage {
		if _, err := r.st.AddApproval(t.Context(), row); err != nil {
			t.Fatal(err)
		}
	}
	if got := r.checks(r.carol, "a"); got[first.ID] != checkOK {
		t.Errorf("the oldest was not read again: %q of %d", got[first.ID], len(got))
	}
}

func TestApprovalCheckReadsThePreviewsAgain(t *testing.T) {
	r := newApprovalRig(t)
	same := r.accepted(r.alice, "a", deleteOrders, "")
	gone := r.accepted(r.alice, "b", actionBody{Kind: actTopicCreate, Topic: "fresh", Partitions: 1, Replication: 1}, "")
	said := r.accepted(r.alice, "b", actionBody{Kind: actProduce, Topic: "orders", Value: "x"}, "")
	if got := r.checks(r.alice, "a"); len(got) != 0 {
		t.Errorf("the author decides nothing: %v", got)
	}
	if got := r.checks(r.carol, "a"); got[same.ID] != checkOK {
		t.Errorf("unchanged: %v", got)
	}
	// The topic of the request to create appears: the preview of now is blocked; a message is never read.
	c, _ := r.reg.Get("b")
	if err := c.src.TopicCreate(t.Context(), "fresh", 1, 1, nil); err != nil {
		t.Fatal(err)
	}
	if got := r.checks(r.carol, "b"); got[gone.ID] != checkBlocked || got[said.ID] != "" {
		t.Errorf("blocked, and no message read: %v", got)
	}
	// The verdict is remembered.
	ca, _ := r.reg.Get("a")
	if err := ca.src.TopicDelete(t.Context(), "orders"); err != nil {
		t.Fatal(err)
	}
	if got := r.checks(r.carol, "a"); got[same.ID] != checkOK {
		t.Errorf("remembered: %v", got)
	}
}

func TestCheckOfAPreview(t *testing.T) {
	a := store.Approval{Kind: actTopicConfig, Preview: json.RawMessage(`{"fingerprint":"f","changes_total":0}`)}
	for _, tc := range []struct {
		pn   previewNow
		want string
	}{
		{previewNow{planOut: &planOut{Fingerprint: "f"}}, checkOK},
		{previewNow{planOut: &planOut{Fingerprint: "g"}}, checkMoved},
		{previewNow{planOut: &planOut{Fingerprint: "f", Blockers: []note{{Code: "x"}}}}, checkBlocked},
		{previewNow{Error: &previewError{status: 404}}, checkBlocked},
		{previewNow{Error: &previewError{status: 502}}, ""},
		{previewNow{Error: &previewError{}}, ""},
	} {
		if got := checkOf(a, &tc.pn); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.pn, got, tc.want)
		}
	}
}

func TestApprovalStatsOfSevenDays(t *testing.T) {
	r := newApprovalRig(t)
	stats := func() *approvalStats {
		t.Helper()
		var got struct {
			Stats *approvalStats `json:"stats"`
		}
		if err := json.Unmarshal([]byte(r.get(t, r.carol, "/api/v1/clusters/a/approvals")), &got); err != nil {
			t.Fatal(err)
		}
		return got.Stats
	}
	refuse := func(after time.Duration) {
		t.Helper()
		a := r.accepted(r.alice, "a", deleteOrders, "")
		r.clk.Advance(after)
		if status, out := r.carol.do("POST", fmt.Sprintf("/api/v1/clusters/a/approvals/%d/refuse", a.ID), map[string]string{"reason": "no"}); status != 200 {
			t.Fatalf("refuse: %d %s", status, out)
		}
	}
	r.accepted(r.alice, "a", deleteOrders, "")
	if got := stats(); got != nil {
		t.Fatalf("nothing decided: %+v", got)
	}
	for _, after := range []time.Duration{time.Minute, 9 * time.Minute, 2 * time.Minute} {
		refuse(after)
	}
	if got := stats(); got == nil || *got != (approvalStats{Days: 7, Decided: 3}) {
		t.Errorf("odd: %+v", got)
	}
	refuse(4 * time.Minute)
	if got := stats(); got == nil || got.Decided != 4 || got.MedianMs != nil {
		t.Errorf("even: %+v", got)
	}
	refuse(3 * time.Minute)
	if got := stats(); got == nil || got.Decided != 5 || got.MedianMs == nil || *got.MedianMs != 180_000 {
		t.Errorf("five: %+v", got)
	}
	r.clk.Advance(8 * 24 * time.Hour)
	// The session of carol does not outlive the week.
	r.carol = r.must("carol", ldaptest.CarolPassword)
	if got := stats(); got != nil {
		t.Errorf("out of the window: %+v", got)
	}
}
