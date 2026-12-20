package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/config"
)

// koncierge check says, in the modes that tell accounts apart, when auth.super_admins names nobody:
// there is no super administrator, hence no screen of the settings. Mode none is not said (see
// checkSuper).
func TestCheckSaysWhenThereIsNoSuperAdministrator(t *testing.T) {
	for name, tc := range map[string]struct {
		auth string
		want string
	}{
		"none":       {"mode: none", ""},
		"local":      {"mode: local", "auth.super_admins names no account"},
		"named":      {"mode: local\n  super_admins: [root]", ""},
		"empty list": {"mode: local\n  super_admins: []", "auth.super_admins names no account"},
	} {
		cfg := writeConfig(t, "server:\n  data_dir: "+filepath.ToSlash(t.TempDir())+"\nauth:\n  "+tc.auth+"\nclusters:\n  - {id: demo, sim: small}\n")
		var out, errOut bytes.Buffer
		if code := run(context.Background(), []string{"check", "-config", cfg}, func(string) string { return "" }, strings.NewReader(""), &out, &errOut); code != 0 {
			t.Fatalf("%s: %d %s", name, code, errOut.String())
		}
		if tc.want == "" && strings.Contains(out.String(), "no super administrator") {
			t.Errorf("%s: says there is none: %s", name, out.String())
		}
		if tc.want != "" && !strings.Contains(out.String(), tc.want) {
			t.Errorf("%s: does not say it: %s", name, out.String())
		}
	}
	// With -cluster, one cluster only: nothing about the settings.
	cfg := writeConfig(t, "server:\n  data_dir: "+filepath.ToSlash(t.TempDir())+"\nauth:\n  mode: local\nclusters:\n  - {id: demo, sim: small}\n")
	var out, errOut bytes.Buffer
	run(context.Background(), []string{"check", "-config", cfg, "-cluster", "demo"}, func(string) string { return "" }, strings.NewReader(""), &out, &errOut)
	if strings.Contains(out.String(), "super administrator") {
		t.Errorf("-cluster: %s", out.String())
	}
}

// 27-R3: the rescue account (the local admin, opened by KONCIERGE_BOOTSTRAP_PASSWORD in directory mode)
// repairs the directory only when auth.super_admins names admin. check says so in directory mode when it
// does not: a note, not an error, and nothing in the other modes.
func TestCheckSaysWhenTheRescueAccountCannotRepairTheDirectory(t *testing.T) {
	const note = "the rescue account"
	f := newBootFixture(t, func(f bootFixture) string { return directoryFile(f, true) })
	file := func(supers string) string {
		return strings.Replace(directoryFile(f, true), "super_admins: [alice, admin]", "super_admins: "+supers, 1)
	}
	for name, tc := range map[string]struct {
		cfg  string
		args []string
		want bool
	}{
		"ldap, admin named":         {file("[alice, admin]"), nil, false},
		"ldap, admin not named":     {file("[alice]"), nil, true},
		"ldap, nobody named":        {file("[]"), nil, true},
		"ldap, one cluster only":    {file("[alice]"), []string{"-cluster", "demo"}, false},
		"local, admin not named":    {strings.Replace(file("[alice]"), "mode: ldap", "mode: local", 1), nil, false},
		"a name that is like admin": {file("[Admin, administrator]"), nil, true},
	} {
		path := writeConfig(t, tc.cfg+"clusters:\n  - {id: demo, sim: small}\n")
		var out, errOut bytes.Buffer
		if code := run(context.Background(), append([]string{"check", "-config", path}, tc.args...), noEnv, strings.NewReader(""), &out, &errOut); code != 0 {
			t.Errorf("%s: exit %d %s%s", name, code, out.String(), errOut.String())
		}
		got := strings.Contains(out.String(), note)
		if got != tc.want {
			t.Errorf("%s: note %v, want %v:\n%s%s", name, got, tc.want, out.String(), errOut.String())
		}
		if got && (!strings.HasPrefix(strings.TrimSpace(lineWith(out.String(), note)), "note:") || strings.Contains(errOut.String(), note)) {
			t.Errorf("%s: it is a note, on the standard output: %s | %s", name, out.String(), errOut.String())
		}
	}
}

func lineWith(text, needle string) string {
	for _, l := range strings.Split(text, "\n") {
		if strings.Contains(l, needle) {
			return l
		}
	}
	return ""
}

// The note on the rescue account holds in oidc mode too.
func TestCheckSaysWhenTheRescueAccountCannotRepairTheProvider(t *testing.T) {
	for supers, want := range map[string]bool{"alice": true, "admin": false} {
		var out strings.Builder
		checkSuper(config.Auth{Mode: auth.ModeOIDC, SuperAdmins: []string{"alice", supers}}, "", &out)
		if got := strings.Contains(out.String(), "the rescue account"); got != want {
			t.Errorf("super_admins with %s: note %v, want %v: %q", supers, got, want, out.String())
		}
	}
}
