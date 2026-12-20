package clusters

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth/ldaptest"
)

// requireRig serves, for the same two objects, a cluster that submits the deletions to approval and one that does not:
//
//	a, n   sim small  (topic orders)
//	g, m   sim gestes (group legacy-reporting)
type requireRig struct {
	*rolesRig
	alice *person
}

func newRequireRig(t *testing.T) *requireRig {
	t.Helper()
	dir := ldaptest.Start(t)
	cluster := func(id, sim, approval string) string {
		return fmt.Sprintf(`
  - id: %s
    sim: %s
    actions: {enabled: true, approval: %s}
    access: {operator_groups: ["%s", "%s"], reader_groups: ["%s"]}`, id, sim, approval, ldaptest.OperatorGroupDN, ldaptest.UnusedGroupDN, ldaptest.ReaderGroupDN)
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
clusters:%s%s%s%s
`, dir.URL, filepath.ToSlash(dir.CAFile), ldaptest.ServiceDN, ldaptest.ServicePass, ldaptest.PeopleBase, ldaptest.GroupBase, ldaptest.ReaderGroupDN,
		cluster("a", "small", "[destructive]"), cluster("n", "small", "[]"), cluster("g", "gestes", "[destructive]"), cluster("m", "gestes", "[]")))
	for _, id := range []string{"g", "m"} {
		c, _ := r.reg.Get(id)
		for i := 0; i < 6; i++ {
			if i%2 == 0 {
				c.coll.CollectTopology(t.Context())
			}
			c.coll.CollectOffsets(t.Context())
			r.clk.Advance(15 * time.Second)
		}
	}
	return &requireRig{rolesRig: r, alice: r.must("alice", ldaptest.AlicePassword)}
}

// run previews body on the cluster and executes it with the fingerprint, the name typed back and, when asked, require_approval.
func (r *requireRig) run(cluster string, body actionBody, require bool) (int, string) {
	r.t.Helper()
	status, out := r.alice.do("POST", "/api/v1/clusters/"+cluster+"/actions/plan", body)
	if status != 200 {
		r.t.Fatalf("plan %s: %d %s", body.Kind, status, out)
	}
	var p planIn
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		r.t.Fatal(err)
	}
	return r.alice.do("POST", "/api/v1/clusters/"+cluster+"/actions/execute", struct {
		actionBody
		Fingerprint     string `json:"fingerprint"`
		Confirm         string `json:"confirm,omitempty"`
		RequireApproval bool   `json:"require_approval,omitempty"`
	}{body, p.Fingerprint, p.Confirm, require})
}

func (r *requireRig) topicThere(cluster, name string) bool {
	r.t.Helper()
	c, _ := r.reg.Get(cluster)
	topo, err := c.src.Topology(r.t.Context())
	if err != nil {
		r.t.Fatal(err)
	}
	return topo.Topic(name) != nil
}

func (r *requireRig) groupThere(cluster, name string) bool {
	r.t.Helper()
	c, _ := r.reg.Get(cluster)
	s, err := c.src.Offsets(r.t.Context(), []string{}, []string{name})
	if err != nil {
		r.t.Fatal(err)
	}
	return len(s.Commits[name]) > 0
}

// A caller that means the deletion to wait for a second operator is refused when the cluster would run it at once: nothing is deleted.
func TestRequireApprovalRefusesWhatWouldRunAtOnce(t *testing.T) {
	r := newRequireRig(t)
	status, out := r.run("n", deleteOrders, true)
	if status != 409 || !strings.Contains(out, "approval_not_required") {
		t.Fatalf("topic: %d %s", status, out)
	}
	if !r.topicThere("n", "orders") {
		t.Error("the topic was deleted")
	}
	del := actionBody{Kind: actGroupDelete, Group: "legacy-reporting"}
	status, out = r.run("m", del, true)
	if status != 409 || !strings.Contains(out, "approval_not_required") {
		t.Fatalf("group: %d %s", status, out)
	}
	if !r.groupThere("m", "legacy-reporting") {
		t.Error("the group was deleted")
	}
}

// Where approval is required, the field changes nothing: a request is made and nothing is deleted.
func TestRequireApprovalOnAClusterThatSubmits(t *testing.T) {
	r := newRequireRig(t)
	status, out := r.run("a", deleteOrders, true)
	if status != 202 || !r.topicThere("a", "orders") {
		t.Fatalf("topic: %d %s", status, out)
	}
	status, out = r.run("g", actionBody{Kind: actGroupDelete, Group: "legacy-reporting"}, true)
	if status != 202 || !r.groupThere("g", "legacy-reporting") {
		t.Fatalf("group: %d %s", status, out)
	}
}

// Without the field, a cluster that does not submit the deletion still runs it at once.
func TestWithoutRequireApprovalTheActionRunsAsBefore(t *testing.T) {
	r := newRequireRig(t)
	if status, out := r.run("n", deleteOrders, false); status != 200 || r.topicThere("n", "orders") {
		t.Fatalf("topic: %d %s", status, out)
	}
	if status, out := r.run("m", actionBody{Kind: actGroupDelete, Group: "legacy-reporting"}, false); status != 200 || r.groupThere("m", "legacy-reporting") {
		t.Fatalf("group: %d %s", status, out)
	}
}
