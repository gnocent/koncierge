package config

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// literalSecret finds a key that holds a secret (password, secret, token, api_key) with a
// value written on the line: the keys that end in _file or _files point to a file instead.
var literalSecret = regexp.MustCompile(`\b[a-z_]*(password|passwd|secret|token|api_key)\b\s*:\s*[^\s,}]`)

// literalSecrets returns the lines of src, not commented out, that write a secret.
func literalSecrets(src string) []string {
	var found []string
	for _, line := range strings.Split(src, "\n") {
		if t := strings.TrimSpace(line); !strings.HasPrefix(t, "#") && literalSecret.MatchString(t) {
			found = append(found, t)
		}
	}
	return found
}

// The example file loads as it is, listens on the machine only, needs no file and writes no
// secret: those come from files (*_file), which stay commented out.
func TestExampleIsNeutral(t *testing.T) {
	cfg, err := Load("../../koncierge.example.yaml")
	if err != nil {
		t.Fatalf("the example does not load: %v", err)
	}
	if cfg.Auth.Mode != "local" || !LoopbackListen(cfg.Server.Listen) || cfg.OpenToNetwork() {
		t.Errorf("the example is not local: mode %q, listen %q", cfg.Auth.Mode, cfg.Server.Listen)
	}
	if len(cfg.Clusters) != 1 || cfg.Clusters[0].Sim == "" {
		t.Errorf("the example must hold one simulated cluster, to check without Kafka: %+v", cfg.Clusters)
	}
	// Same for the example and for the reference, whose commented blocks are the ones that a user copies.
	for _, name := range []string{"koncierge.example.yaml", "koncierge.reference.yaml"} {
		b, err := os.ReadFile("../../" + name)
		if err != nil {
			t.Fatal(err)
		}
		if found := literalSecrets(string(b)); len(found) > 0 {
			t.Errorf("secrets written in %s: %q", name, found)
		}
		// Nor is a comment of it taken for a secret, on a line or over several: a user who copies it into the
		// settings would be refused for the example itself (27-R3).
		if lines := commentSecretLines(string(b)); len(lines) > 0 {
			t.Errorf("comments of %s that look like a secret, at lines %v", name, lines)
		}
	}
}

// The detector sees a secret written in a block or in a flow, and lets a file and a comment pass.
func TestLiteralSecretsDetector(t *testing.T) {
	for _, bad := range []string{
		"    bind_password: koncierge-banc",
		"  password: x",
		"    sasl: {mechanism: PLAIN, username: u, password: x}",
		"    token: abc",
		"  - api_key: abc",
		"    keystore_password: x",
	} {
		if len(literalSecrets(bad)) != 1 {
			t.Errorf("not seen: %q", bad)
		}
	}
	for _, ok := range []string{
		"    bind_password_file: ldap-bind.pw",
		"    sasl: {mechanism: PLAIN, username: u, password_file: kafka.pw}",
		"  # password: x",
		"    token_file: connect.token",
		"    api_key_file: llm.key",
	} {
		if len(literalSecrets(ok)) != 0 {
			t.Errorf("seen at wrong: %q", ok)
		}
	}
}
