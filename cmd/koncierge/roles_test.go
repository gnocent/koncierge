package main

import (
	"bytes"
	"context"
	"io"
	"maps"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/clock"
	"koncierge/internal/store"
)

// The roles of a local account on the clusters: given at its creation, changed
// afterwards (the sessions end), shown by the list; what the configuration does
// not know is refused.
func TestUserRoles(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	cfg := writeConfig(t, "server:\n  data_dir: "+filepath.ToSlash(dir)+"\nauth:\n  mode: local\nclusters:\n  - {id: banc, sim: small}\n  - {id: demo, sim: small}\n  - {id: atelier, sim: small}\n")
	env := map[string]string{"KONCIERGE_PASSWORD": "a-long-enough-pw"}
	getenv := func(k string) string { return env[k] }
	runUser := func(args ...string) (int, string, string) {
		var out, errOut bytes.Buffer
		code := run(ctx, append([]string{"user"}, args...), getenv, strings.NewReader(""), &out, &errOut)
		return code, out.String(), errOut.String()
	}
	roles := func(name string) (string, map[string]string) {
		t.Helper()
		st, err := store.Open(ctx, dir, clock.Real{})
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		u, err := st.User(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		on, err := st.UserClusterRoles(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		return u.Role, on
	}

	for name, args := range map[string][]string{
		"no role":                 {"add", "alice", "-cluster", "banc=operator", "-config", cfg},
		"unknown role":            {"add", "alice", "-role", "admin", "-config", cfg},
		"role without a change":   {"role", "alice", "-config", cfg},
		"role with a bad role":    {"role", "alice", "-role", "default", "-config", cfg},
		"role without a name":     {"role", "-role", "none", "-config", cfg},
		"default at the creation": {"add", "alice", "-role", "none", "-cluster", "banc=default", "-config", cfg},
	} {
		if code, _, errOut := runUser(args...); code == 0 || errOut == "" {
			t.Errorf("%s: exit code %d, stderr %q", name, code, errOut)
		}
	}
	for name, tc := range map[string]struct{ cluster, want string }{
		"unknown cluster": {"nope=reader", "not a cluster of the configuration"},
		"no equal sign":   {"banc", "expected id=role"},
		"unknown role":    {"banc=admin", "expected reader, operator or none"},
		"given twice":     {"banc=reader,banc=none", "given twice"},
	} {
		if code, _, errOut := runUser("add", "alice", "-role", "none", "-cluster", tc.cluster, "-config", cfg); code != 1 || !strings.Contains(errOut, tc.want) {
			t.Errorf("%s: exit code %d, stderr %q", name, code, errOut)
		}
	}

	// An account with no global role and roles on two clusters.
	if code, _, errOut := runUser("add", "alice", "-role", "none", "-cluster", "banc=operator,demo=reader", "-config", cfg); code != 0 {
		t.Fatalf("add: %d %q", code, errOut)
	}
	if role, on := roles("alice"); role != "none" || !maps.Equal(on, map[string]string{"banc": "operator", "demo": "reader"}) {
		t.Errorf("alice: %q %v", role, on)
	}
	// An account without roles on clusters, as before.
	if code, _, errOut := runUser("add", "bob", "-role", "reader", "-config", cfg); code != 0 {
		t.Fatalf("add bob: %d %q", code, errOut)
	}
	if role, on := roles("bob"); role != "reader" || len(on) != 0 {
		t.Errorf("bob: %q %v", role, on)
	}

	// Changing the roles ends the sessions; changing nothing does not.
	st, _ := store.Open(ctx, dir, clock.Real{})
	now := time.Now().UnixMilli()
	if err := st.CreateSession(ctx, store.Session{TokenHash: "h1", User: "alice", CSRF: "c", CreatedMs: now, LastSeenMs: now, ExpiresMs: now + 3600_000}); err != nil {
		t.Fatal(err)
	}
	st.SaveUser(ctx, store.User{Name: "dir", Role: "reader", Source: auth.SourceLDAP})
	st.Close()
	has := func() bool {
		st, _ := store.Open(ctx, dir, clock.Real{})
		defer st.Close()
		_, err := st.SessionByHash(ctx, "h1")
		return err == nil
	}
	if code, out, errOut := runUser("role", "alice", "-cluster", "banc=operator", "-config", cfg); code != 0 || !has() {
		t.Errorf("role without a change: %d %q %q, session open: %v", code, out, errOut, has())
	}
	if code, out, errOut := runUser("role", "alice", "-cluster", "atelier=operator,demo=default", "-role", "reader", "-config", cfg); code != 0 || !strings.Contains(out, "alice: reader, atelier=operator,banc=operator") {
		t.Errorf("role: %d %q %q", code, out, errOut)
	}
	if has() {
		t.Error("the session of the old roles is still open")
	}
	if role, on := roles("alice"); role != "reader" || !maps.Equal(on, map[string]string{"banc": "operator", "atelier": "operator"}) {
		t.Errorf("alice after the change: %q %v", role, on)
	}
	if code, _, errOut := runUser("role", "alice", "-cluster", "nope=none", "-config", cfg); code != 1 || !strings.Contains(errOut, "not a cluster of the configuration") {
		t.Errorf("unknown cluster: %d %q", code, errOut)
	}
	if code, _, errOut := runUser("role", "nobody", "-role", "none", "-config", cfg); code != 1 || !strings.Contains(errOut, "not found") {
		t.Errorf("unknown account: %d %q", code, errOut)
	}
	if code, _, errOut := runUser("role", "dir", "-role", "none", "-config", cfg); code != 1 || !strings.Contains(errOut, "not a local account") {
		t.Errorf("directory account: %d %q", code, errOut)
	}
	if code, _, errOut := runUser("role", "bob", "-role", "none", "-config", cfg); code != 0 {
		t.Errorf("role none: %d %q", code, errOut)
	}
	if role, on := roles("bob"); role != "none" || len(on) != 0 {
		t.Errorf("bob after the change: %q %v", role, on)
	}

	// The list shows the roles on the clusters, the audit trail the changes.
	code, out, errOut := runUser("list", "-config", cfg)
	if code != 0 {
		t.Fatalf("list: %d %q", code, errOut)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 4 || !strings.HasSuffix(lines[0], "CLUSTERS") || !strings.HasSuffix(lines[1], "atelier=operator,banc=operator") || !strings.HasSuffix(lines[2], "-") {
		t.Errorf("list:\n%s", out)
	}
	st, _ = store.Open(ctx, dir, clock.Real{})
	defer st.Close()
	entries, _ := st.Audits(ctx, 20, 0)
	actions := map[string]int{}
	for _, a := range entries {
		actions[a.Action]++
	}
	if actions["user.add"] != 2 || actions["user.role"] != 3 {
		t.Errorf("audit: %v", actions)
	}
}

// The line of a change of roles keeps what the account had before it.
func TestUserRoleKeepsWhatWasBefore(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir(), clock.Real{})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.CreateUser(ctx, store.User{Name: "alice", Role: "reader", Source: auth.SourceLocal, Password: "x"}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateUserRoles(ctx, "alice", "reader", map[string]string{"banc": "operator"}); err != nil {
		t.Fatal(err)
	}
	if err := userRole(ctx, st, "alice", "operator", map[string]string{"banc": "default"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	got, err := st.Audits(ctx, 1, 0)
	if err != nil || len(got) != 1 || !strings.Contains(string(got[0].Details), `"before":{"clusters":{"banc":"operator"},"role":"reader"}`) {
		t.Errorf("%+v %v", got, err)
	}
}
