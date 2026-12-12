package config

import (
	"os"
	"strings"
	"testing"
)

// The commented block "access" of the reference file, and the line
// "actions.security", are valid once uncommented (the block "teams" has its
// own test): the reference is the documentation of the options of the v7.
func TestExampleCoversAccessAndSecurityActions(t *testing.T) {
	b, err := os.ReadFile("../../koncierge.reference.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var access, security []string
	in := ""
	for _, line := range strings.Split(string(b), "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "# access:":
			in = "access"
		case trimmed == "#   security: false":
			security = append(security, "      security: true")
		case in == "access" && strings.HasPrefix(trimmed, "#   "):
		default:
			in = ""
		}
		if in == "access" {
			access = append(access, "    "+strings.TrimPrefix(strings.TrimPrefix(trimmed, "#"), " "))
		}
	}
	if len(access) != 3 || len(security) != 1 {
		t.Fatalf("the reference misses the access block (%q) or actions.security (%q)", access, security)
	}
	src := "auth:\n  mode: ldap\n  ldap: {url: ldap://x, user_base_dn: dc=x, bind_dn: cn=s, bind_password: p}\n" +
		"clusters:\n  - id: banc\n    bootstrap: [localhost:9092]\n" + strings.Join(access, "\n") + "\n" +
		"    actions:\n      enabled: true\n" + strings.Join(security, "\n") + "\n"
	cfg, err := Parse([]byte(src))
	if err != nil {
		t.Fatalf("%v\n%s", err, src)
	}
	c := cfg.Clusters[0]
	if c.Access == nil || len(c.Access.ReaderGroups) != 1 || len(c.Access.OperatorGroups) != 1 || !c.Actions.Security {
		t.Errorf("access %+v, actions %+v", c.Access, c.Actions)
	}
}
