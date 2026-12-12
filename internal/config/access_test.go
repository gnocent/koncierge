package config

import (
	"strings"
	"testing"
)

// The groups of a cluster (access) are read, and checked: they go with the
// directory, name at least one group, and make the global groups optional only
// when every cluster has some of its own.
func TestClusterAccess(t *testing.T) {
	ldap := func(global string) string {
		return "auth:\n  mode: ldap\n  ldap: {url: ldap://x, user_base_dn: dc=x, bind_dn: cn=s, bind_password: p" + global + "}\n"
	}
	cluster := func(id, access string) string {
		return "  - {id: " + id + ", sim: small" + access + "}\n"
	}
	const readers = ", reader_groups: [cn=r]"
	cfg, err := Parse([]byte(ldap(readers) + "clusters:\n" +
		cluster("a", ", access: {operator_groups: [cn=ops], reader_groups: [cn=ro]}") + cluster("b", "")))
	if err != nil {
		t.Fatal(err)
	}
	a, b := cfg.Clusters[0].Access, cfg.Clusters[1].Access
	if a == nil || len(a.OperatorGroups) != 1 || a.OperatorGroups[0] != "cn=ops" || len(a.ReaderGroups) != 1 || a.ReaderGroups[0] != "cn=ro" {
		t.Errorf("access of a: %+v", a)
	}
	if b != nil {
		t.Errorf("access of b: %+v", b)
	}
	// Every cluster has groups of its own: the global ones are not needed.
	if _, err := Parse([]byte(ldap("") + "clusters:\n" + cluster("a", ", access: {operator_groups: [cn=ops]}"))); err != nil {
		t.Errorf("groups of the clusters only: %v", err)
	}
	for name, tc := range map[string]struct{ src, want string }{
		"local accounts":    {"auth:\n  mode: local\nclusters:\n" + cluster("a", ", access: {operator_groups: [cn=ops]}"), "clusters[0].access"},
		"no authentication": {"clusters:\n" + cluster("a", ", access: {operator_groups: [cn=ops]}"), "clusters[0].access"},
		"no group":          {ldap(readers) + "clusters:\n" + cluster("a", "") + cluster("b", ", access: {}"), "clusters[1].access"},
		"empty lists":       {ldap(readers) + "clusters:\n" + cluster("a", ", access: {reader_groups: [], operator_groups: []}"), "clusters[0].access"},
		"blank group":       {ldap(readers) + "clusters:\n" + cluster("a", ", access: {reader_groups: ['  ']}"), "clusters[0].access"},
		"unknown key":       {ldap(readers) + "clusters:\n" + cluster("a", ", access: {admin_groups: [cn=x]}"), "admin_groups"},
		"no group anywhere": {ldap("") + "clusters:\n" + cluster("a", ""), "operator_groups or reader_groups"},
		// A cluster left to the global roles needs a global group.
		"a cluster without groups": {ldap("") + "clusters:\n" + cluster("a", ", access: {operator_groups: [cn=ops]}") + cluster("b", ""), "operator_groups or reader_groups"},
	} {
		if _, err := Parse([]byte(tc.src)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want an error about %s", name, err, tc.want)
		}
	}
}
