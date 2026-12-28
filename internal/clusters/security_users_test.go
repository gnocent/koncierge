package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/security"
)

type usersBody struct {
	State string    `json:"state"`
	Total int       `json:"total"`
	Items []userOut `json:"items"`
}

func TestNoACLLeavesTheSuperUsersOut(t *testing.T) {
	r := rigWith(t, securitySim)
	r.run(2)
	addBareAccount(t, r)
	supers := superUsers(t, r)
	var all, bare usersBody
	r.get("/api/v1/clusters/demo/security/users?limit=10000", &all)
	r.get("/api/v1/clusters/demo/security/users?limit=10000&no_acl=1", &bare)
	of := func(l usersBody) []string {
		var out []string
		for _, u := range l.Items {
			out = append(out, security.Principal(u.Name))
		}
		return out
	}
	super := slices.IndexFunc(all.Items, func(u userOut) bool {
		return slices.Contains(supers, security.Principal(u.Name)) && u.ACLCount != nil && *u.ACLCount == 0
	})
	if super < 0 || len(bare.Items) == 0 {
		t.Fatalf("no super user without ACL among %v (%v), or no bare account: %v", of(all), supers, of(bare))
	}
	for _, p := range of(bare) {
		if slices.Contains(supers, p) {
			t.Errorf("%s is a super user", p)
		}
	}
}

// super.users are Kafka's: whoever reads the page is told them, a tool too, as /security and /security/rights tell them.
func TestTheUsersTellSuperToEveryReader(t *testing.T) {
	dir := ldaptest.Start(t)
	r := serveRoles(t, fmt.Sprintf(`
auth:
  mode: ldap
  super_admins: [alice]
  ldap: {url: "%s", ca_file: "%s", bind_dn: "%s", bind_password: "%s", user_base_dn: "%s", group_base_dn: "%s", reader_groups: ["%s"]}
clusters:
  - {id: a, sim: small}
`, dir.URL, filepath.ToSlash(dir.CAFile), ldaptest.ServiceDN, ldaptest.ServicePass, ldaptest.PeopleBase, ldaptest.GroupBase, ldaptest.OperatorGroupDN))
	const path = "/api/v1/clusters/a/security/users"
	told := func(body []byte) bool {
		var l usersOut
		if err := json.Unmarshal(body, &l); err != nil || len(l.Items) == 0 {
			t.Fatalf("%v: %s", err, body)
		}
		return l.Summary != nil && l.Summary.Supers != nil && slices.ContainsFunc(l.Items, func(u userOut) bool { return u.SuperUser != nil })
	}
	status, body := r.must("alice", ldaptest.AlicePassword).do("GET", path, nil)
	if status != 200 || !told([]byte(body)) {
		t.Errorf("a super administrator: %d %s", status, body)
	}
	status, raw, err := r.server.Call(context.Background(), auth.User{Name: "alice", Role: auth.RoleReader, Super: true}, "GET", path, nil)
	if err != nil || status != 200 || !told(raw) {
		t.Errorf("a tool: %d %v %s", status, err, raw)
	}
}

// The summary counts every account, whatever the filters and the page.
func TestUsersSummary(t *testing.T) {
	r := rigWith(t, securitySim)
	r.run(2)
	var all, one usersOut
	r.get("/api/v1/clusters/demo/security/users?limit=10000", &all)
	r.get("/api/v1/clusters/demo/security/users?limit=1&q=orders", &one)
	if all.Summary == nil || all.Summary.Accounts != all.Total || all.Summary.Review == nil || all.Summary.Review.GoneTopic == nil || len(all.Families) == 0 {
		t.Fatalf("%+v, %d families", all.Summary, len(all.Families))
	}
	if one.Summary == nil || one.Summary.Accounts != all.Summary.Accounts || *one.Summary.Review.GoneTopic != *all.Summary.Review.GoneTopic || len(one.Items) != 1 {
		t.Errorf("filtered: %+v", one.Summary)
	}
	if u := one.Items[0]; u.AccountReview == nil || u.Weak == nil || len(u.Reads)+len(u.Writes) == 0 {
		t.Errorf("%+v", u)
	}
}

// quotas=0 spares the effective quotas of the page; account= gives them back for the one account opened, by its exact name.
func TestUsersWithoutQuotas(t *testing.T) {
	r := rigWith(t, securitySim)
	r.run(2)
	var bare, one, named usersOut
	r.get("/api/v1/clusters/demo/security/users?quotas=0", &bare)
	r.get("/api/v1/clusters/demo/security/users?quotas=0&account=contractor", &one)
	r.get("/api/v1/clusters/demo/security/users?account=contract", &named)
	if len(bare.Items) < 2 || slices.ContainsFunc(bare.Items, func(u userOut) bool { return u.Quotas != nil }) {
		t.Errorf("quotas=0: %+v", bare.Items)
	}
	if one.Total != 1 || one.Items[0].Name != "contractor" || len(one.Items[0].Quotas) == 0 || one.Summary.Accounts != bare.Total {
		t.Errorf("account=contractor: %+v", one.Items)
	}
	if named.Total != 0 {
		t.Errorf("account=contract: %+v", named.Items)
	}
	if status := r.get("/api/v1/clusters/demo/security/users?quotas=no", nil); status != 400 {
		t.Errorf("quotas=no: %d", status)
	}
}
