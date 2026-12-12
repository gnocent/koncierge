package clusters

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/config"
)

// sharedRolesRig serves a cluster "e" that alice operates and bob reads: two rights on the same cluster, so the same keys.
func sharedRolesRig(t *testing.T) *rolesRig {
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
    reader_groups: ["%[7]s"]
clusters:
  - id: e
    sim: small
    actions: {enabled: true}
    access: {operator_groups: ["%[8]s"], reader_groups: ["%[7]s"]}
`, dir.URL, filepath.ToSlash(dir.CAFile), ldaptest.ServiceDN, ldaptest.ServicePass, ldaptest.PeopleBase, ldaptest.GroupBase,
		ldaptest.ReaderGroupDN, ldaptest.OperatorGroupDN))
	r.reg.SetTeams([]config.Team{{Name: "payments"}})
	return r
}

// Review 23: the operator and the reader ask the same chronicle of the same cluster, one after the other and in both orders: nothing
// reserved (gesture, author drawn from the journal, audit entry) passes from one right to the other by the memory or a common key.
func TestChronicleSameKeyOperatorThenReaderAndBack(t *testing.T) {
	for _, order := range [][2]string{{"alice", "bob"}, {"bob", "alice"}} {
		r := sharedRolesRig(t)
		pw := map[string]string{"alice": ldaptest.AlicePassword, "bob": ldaptest.BobPassword}
		who := map[string]*person{}
		for n, p := range pw {
			who[n] = r.must(n, p)
		}
		now := r.clk.Now().UnixMilli()
		if _, err := r.st.Meta.Exec(`INSERT INTO audit(ts, actor, action, target, details) VALUES (?,?,?,?,?)`, now-1000, "alice", "action.topic.config", "e/orders", `{"secret":"x"}`); err != nil {
			t.Fatal(err)
		}
		at := time.UnixMilli(now).UTC().Format(time.RFC3339)
		for _, q := range []string{
			"kind=topic&name=orders", "kind=topic&name=orders&near=near", "kind=topic&name=orders&before=" + at, "kind=topic&name=orders&near=near&before=" + at + "&back=2h",
		} {
			for _, n := range order {
				s, out := who[n].do("GET", "/api/v1/clusters/e/chronicle?"+q, nil)
				if s != 200 {
					t.Fatalf("%s %s: %d %s", n, q, s, out)
				}
				op := n == "alice"
				has := strings.Contains(out, `"gesture"`)
				if op != has || strings.Contains(out, `"gestures":true`) != op {
					t.Errorf("%v: %s asks %s: gesture in the answer %v, right to see %v: %s", order, n, q, has, op, out)
				}
				if !op && (strings.Contains(out, "audit_id") || strings.Contains(out, "alice") || strings.Contains(out, "secret")) {
					t.Errorf("%v: the reader gets what the journal holds: %s", order, out)
				}
			}
		}
	}
}
