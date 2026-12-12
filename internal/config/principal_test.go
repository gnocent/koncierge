package config

import (
	"strings"
	"testing"
)

// The principal of a cluster is read as written, DN with commas included; it is refused
// where it would contradict the SASL user, or be a blank; and a cluster is "by certificate"
// only without SASL and with a client certificate.
func TestThePrincipalOfAClusterIsChecked(t *testing.T) {
	const head = "clusters:\n  - id: a\n    bootstrap: [a]\n"
	cfg, err := Parse([]byte(head + "    tls: {enabled: true, cert_file: c.crt, key_file: c.key}\n    principal: \"User:CN=appli-b,OU=Apps+UID=42,O=Société Générale,C=FR\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Clusters[0].Principal; got != "User:CN=appli-b,OU=Apps+UID=42,O=Société Générale,C=FR" {
		t.Errorf("principal: %q", got)
	}
	for name, bad := range map[string]string{
		"with SASL":  "    sasl: {mechanism: PLAIN, username: u, password: p}\n    principal: User:u\n",
		"blank":      "    principal: \" CN=a \"\n",
		"only User:": "    principal: \"User:\"\n",
		"control":    "    principal: \"User:a\\nb\"\n",
	} {
		if _, err := Parse([]byte(head + bad)); err == nil || !strings.Contains(err.Error(), "principal") {
			t.Errorf("%s: %v", name, err)
		}
	}
	for yaml, want := range map[string]bool{
		"    tls: {enabled: true, cert_file: c.crt, key_file: c.key}\n":          true,
		"    tls: {enabled: true, keystore_file: k.p12, keystore_password: x}\n": true,
		"    tls: {enabled: true, ca_file: ca.pem}\n":                            false,
		"": false,
		"    sasl: {mechanism: PLAIN, username: u, password: p}\n    tls: {enabled: true, cert_file: c.crt, key_file: c.key}\n": false,
	} {
		cfg, err := Parse([]byte(head + yaml))
		if err != nil {
			t.Fatalf("%q: %v", yaml, err)
		}
		if got := cfg.Clusters[0].ByCertificate(); got != want {
			t.Errorf("%q: ByCertificate = %v", yaml, got)
		}
	}
}

// The wildcard is not the principal of anyone: `*` and `User:*` are refused (the key would count as
// given while naming no account), and a DN that holds a * is still a name.
func TestThePrincipalIsNotAWildcard(t *testing.T) {
	const head = "clusters:\n  - id: a\n    bootstrap: [a]\n    tls: {enabled: true, cert_file: c.crt, key_file: c.key}\n"
	for _, bad := range []string{"*", "User:*"} {
		if _, err := Parse([]byte(head + "    principal: \"" + bad + "\"\n")); err == nil || !strings.Contains(err.Error(), "principal") || !strings.Contains(err.Error(), "wildcard") {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if _, err := Parse([]byte(head + "    principal: \"User:CN=*.apps.banc.fr,O=Banc\"\n")); err != nil {
		t.Errorf("a DN with a *: %v", err)
	}
}

// A cluster reached by a client certificate with the security actions open needs the principal
// key: without it Koncierge cannot know which account is its own, and could take its rights away.
// The configuration is refused, with what to set; with the key, without actions.security, with SASL
// or on a simulated cluster, it is accepted.
func TestSecurityActionsByCertificateNeedThePrincipal(t *testing.T) {
	const head = "clusters:\n  - id: a\n    bootstrap: [a]\n"
	const cert = "    tls: {enabled: true, cert_file: c.crt, key_file: c.key}\n"
	const open = "    actions: {enabled: true, security: true}\n"
	_, err := Parse([]byte(head + cert + open))
	if err == nil {
		t.Fatal("a certificate, actions.security and no principal was accepted")
	}
	for _, want := range []string{"clusters[0]", "actions.security", "principal", "certificate"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the message does not say %q: %v", want, err)
		}
	}
	for name, ok := range map[string]string{
		"with the key":             cert + open + "    principal: \"User:CN=koncierge\"\n",
		"security closed":          cert + "    actions: {enabled: true}\n",
		"security without actions": cert + "    actions: {security: true}\n",
		"no actions":               cert,
		"SASL":                     "    sasl: {mechanism: PLAIN, username: u, password: p}\n" + cert + open,
		"simulated":                "    sim: small\n" + cert + open,
	} {
		if _, err := Parse([]byte(head + ok)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
