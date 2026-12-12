package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// auth.super_admins and server.secrets_dir are read from the file only: they are checked, and
// nothing uses them yet.
func TestSuperAdminsAndSecretsDirAreChecked(t *testing.T) {
	dir := filepath.ToSlash(t.TempDir())
	file := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, src := range map[string]string{
		"names with local":     "auth:\n  mode: local\n  super_admins: [admin, alice]\n",
		"names with ldap":      "auth:\n  mode: ldap\n  super_admins: [alice]\n  ldap: {url: ldap://x, user_base_dn: dc=x, reader_groups: [cn=r], bind_dn: cn=b, bind_password: p}\n",
		"empty list with none": "auth:\n  mode: none\n  super_admins: []\n",
		"no secrets_dir":       "server:\n  listen: 127.0.0.1:1\n",
		"existing secrets_dir": "server:\n  secrets_dir: " + dir + "\n",
	} {
		if _, err := Parse([]byte(src)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	cfg, err := Parse([]byte("auth:\n  mode: local\n  super_admins: [admin, alice]\nserver:\n  secrets_dir: " + dir + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Auth.SuperAdmins) != 2 || cfg.Auth.SuperAdmins[1] != "alice" || cfg.Server.SecretsDir != dir {
		t.Errorf("keys not read: %+v %q", cfg.Auth.SuperAdmins, cfg.Server.SecretsDir)
	}
	for name, c := range map[string]struct{ src, want string }{
		"names with none":      {"auth:\n  mode: none\n  super_admins: [admin]\n", "auth.super_admins"},
		"names with no mode":   {"auth:\n  super_admins: [admin]\n", "auth.super_admins"},
		"empty name":           {"auth:\n  mode: local\n  super_admins: ['']\n", "super_admins[0]"},
		"spaces around":        {"auth:\n  mode: local\n  super_admins: [' admin']\n", "super_admins[0]"},
		"duplicate":            {"auth:\n  mode: local\n  super_admins: [a, b, a]\n", "super_admins[2]"},
		"relative secrets_dir": {"server:\n  secrets_dir: secrets\n", "absolute"},
		"missing secrets_dir":  {"server:\n  secrets_dir: " + dir + "/nope\n", "existing folder"},
		"file as secrets_dir":  {"server:\n  secrets_dir: " + filepath.ToSlash(file) + "\n", "existing folder"},
	} {
		if _, err := Parse([]byte(c.src)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want one with %q", name, err, c.want)
		}
	}
}
