package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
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

// The accounts are told by where they come from: the page of a certificate origin holds the accounts that the certificates name, with
// the listeners that name them and the name that each gives; without `origin` nothing changes for a cluster of SCRAM accounts.
func TestUsersByOrigin(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: certificates\n")
	r.run(2)
	const path = "/api/v1/clusters/demo/security/users?limit=10000"
	var def, certs, unknown usersOut
	r.get(path, &def)
	r.get(path+"&origin=certificate", &certs)
	r.get(path+"&origin=unknown", &unknown)
	if def.Total != 0 || def.Origins[originCertificate] < 15 || def.Origins[originPassword] != 0 || len(def.Listeners) < 2 {
		t.Errorf("by default: %d accounts, origins %v, %d listeners", def.Total, def.Origins, len(def.Listeners))
	}
	if certs.State != security.StateOK || certs.Total != certs.Origins[originCertificate] || certs.Total < 15 || unknown.Total != unknown.Origins[originUnknown] {
		t.Fatalf("certificate: %s, %d accounts, origins %v; unknown: %d", certs.State, certs.Total, certs.Origins, unknown.Total)
	}
	if s := certs.Summary; s == nil || s.Accounts != certs.Total || s.Never != 1 || s.NeverACLs != 2 || s.NeverElsewhere != 0 || !s.NeverKnown {
		t.Errorf("summary: %+v", s)
	}
	// The other blocks do not take it for theirs, and say that there is one.
	for _, other := range []usersOut{def, unknown} {
		if s := other.Summary; s != nil && (s.Never != 0 || s.NeverACLs != 0 || s.NeverElsewhere != 1) {
			t.Errorf("the summary of another block: %+v", s)
		}
	}
	var spaced *userOut
	for i, u := range certs.Items {
		if u.Mechanisms == nil || u.CN == "" && strings.HasPrefix(u.Name, "CN=") {
			t.Errorf("%s: mechanisms %v, cn %q", u.Name, u.Mechanisms, u.CN)
		}
		if u.Name == "CN=facturation, OU=Paiement, O=Exemple" {
			spaced = &certs.Items[i]
		}
	}
	if spaced == nil || !spaced.Never || spaced.NeverWhy != neverSpaces || spaced.CN != "facturation" || spaced.OU != "Paiement" {
		t.Fatalf("%+v", spaced)
	}
	var partners *listenerGives
	for i, g := range spaced.Names {
		if g.Listener == "PARTENAIRES" {
			partners = &spaced.Names[i]
		}
	}
	if partners == nil || partners.Gives != security.GivesNo || partners.Name != "facturation" {
		t.Errorf("names: %+v", spaced.Names)
	}
	var served struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	r.get(path+"&origin=certificate&account="+url.QueryEscape(spaced.Name), &served)
	if len(served.Items) != 1 || string(served.Items[0]["mechanisms"]) != "[]" || served.Items[0]["names"][0] != '[' {
		t.Errorf("served: %v", served.Items)
	}
	if status := r.get("/api/v1/clusters/demo/security/users?origin=ldap", nil); status != 400 {
		t.Errorf("origin=ldap: %d", status)
	}
	var small usersOut
	sm := newRig(t)
	sm.run(2)
	sm.get("/api/v1/clusters/demo/security/users?limit=10000", &small)
	if small.Total == 0 || small.Origins[originPassword] != small.Total || small.Origins[originCertificate] != 0 || small.Items[0].Never || small.Items[0].Names != nil {
		t.Errorf("small: %d accounts, origins %v", small.Total, small.Origins)
	}
	var none usersOut
	sm.get("/api/v1/clusters/demo/security/users?origin=certificate", &none)
	if none.State != security.StateOK || none.Total != 0 || len(none.Items) != 0 {
		t.Errorf("small, certificate: %+v", none.Page)
	}
}

// onlyQuotas is a cluster whose account for Koncierge may read the quotas, neither the ACLs nor the SCRAM accounts.
type onlyQuotas struct{ *refusingRead }

func (s onlyQuotas) Quotas(ctx context.Context) ([]security.Quota, error) {
	return s.Source.Quotas(ctx)
}

// Neither the ACLs nor the SCRAM accounts can be read: the quotas alone name accounts, whose origin is not known. The page is the one
// of the quotas, it says that the ACLs are missing and why each account is there, and it accuses no name.
func TestUsersByOriginWithoutTheACLs(t *testing.T) {
	r := rigWith(t, securitySim)
	r.run(2)
	r.c.src = onlyQuotas{&refusingRead{Source: r.c.src, err: security.ErrDenied}}
	var got usersOut
	r.get("/api/v1/clusters/demo/security/users?limit=10000&origin=unknown", &got)
	if got.State != security.StateOK || got.Total == 0 || got.Total != got.Origins[originUnknown] || got.ACLs == nil || got.ACLs.State != security.StateDenied {
		t.Fatalf("%s, %d accounts, origins %v, ACLs %+v", got.State, got.Total, got.Origins, got.ACLs)
	}
	for _, u := range got.Items {
		if u.Why != "scram_unread" || u.Never || u.ACLCount != nil {
			t.Errorf("%+v", u)
		}
	}
	if got.Summary.Never != 0 || got.Summary.NeverACLs != 0 || got.Summary.NeverKnown {
		t.Errorf("summary: %+v", got.Summary)
	}
	var password usersOut
	if r.get("/api/v1/clusters/demo/security/users", &password); password.State != security.StateDenied || password.Total != 0 {
		t.Errorf("password: %s, %d accounts", password.State, password.Total)
	}
}

// The overview counts the accounts that the certificates name, beside those of SCRAM.
func TestSecurityOfAClusterCountsTheCertificates(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: certificates\n")
	r.run(2)
	var got struct {
		Users struct {
			Count       int `json:"count"`
			Certificate int `json:"certificate"`
		} `json:"users"`
	}
	r.get("/api/v1/clusters/demo/security", &got)
	if got.Users.Count != 0 || got.Users.Certificate < 15 {
		t.Errorf("%+v", got.Users)
	}
}
