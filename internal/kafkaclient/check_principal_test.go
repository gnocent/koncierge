package kafkaclient

import (
	"strings"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/security"
)

// A client certificate gives its principal by the key of the cluster, believed as written: the line
// of the ACLs says when no ACL of the cluster names it, which a misspelt key does.
func TestACLsLineWarnsOfAPrincipalNoACLNames(t *testing.T) {
	acls := []security.ACL{
		{ResourceType: security.Topic, Name: "t", Principal: "User:CN=appli-b,O=Banc,C=FR"},
		{ResourceType: security.Topic, Name: "*", Principal: "User:*"},
	}
	cert := config.Cluster{TLS: config.TLS{Enabled: true, CertFile: "c.crt", KeyFile: "c.key"}}

	for _, tc := range []struct {
		name, principal string
		warns           bool
	}{
		{"as written", "User:CN=appli-b,O=Banc,C=FR", false},
		{"User: left out", "CN=appli-b,O=Banc,C=FR", false},
		{"elements in another order", "User:CN=appli-b,C=FR,O=Banc", true},
		{"no key", "", false},
	} {
		cfg := cert
		cfg.Principal = tc.principal
		got := unnamedPrincipal(cfg, acls)
		if (got != "") != tc.warns || (tc.warns && !strings.Contains(got, tc.principal)) {
			t.Errorf("%s: %q", tc.name, got)
		}
	}

	sasl := config.Cluster{SASL: config.SASL{Mechanism: "PLAIN", Username: "u"}, TLS: cert.TLS, Principal: "User:nobody"}
	if got := unnamedPrincipal(sasl, acls); got != "" {
		t.Errorf("with SASL the user is the principal, not the key: %q", got)
	}
}
