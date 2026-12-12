package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

func noEnv(string) string { return "" }

func TestVersion(t *testing.T) {
	var out bytes.Buffer
	if code := run(context.Background(), []string{"version"}, noEnv, nil, &out, io.Discard); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	if !strings.HasPrefix(out.String(), "koncierge dev") {
		t.Errorf("unexpected output %q", out.String())
	}
}

func TestUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"frobnicate"}, {"user"}, {"user", "frobnicate"}, {"user", "add"}, {"user", "add", "alice"}, {"user", "add", "alice", "-role", "root"}, {"serve", "extra"}, {"serve", "-bogus"}, {"backup"}, {"backup", "a", "b"}, {"backup", "-bogus", "a"}} {
		var errOut bytes.Buffer
		if code := run(context.Background(), args, noEnv, nil, io.Discard, &errOut); code != 2 {
			t.Errorf("%v: exit code %d", args, code)
		}
		if errOut.Len() == 0 {
			t.Errorf("%v: nothing on stderr", args)
		}
	}
	var out bytes.Buffer
	if code := run(context.Background(), []string{"help"}, noEnv, nil, &out, io.Discard); code != 0 || !strings.Contains(out.String(), "Usage:") {
		t.Errorf("help: %d %q", code, out.String())
	}
}

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "koncierge.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestServeRejectsInvalidConfig(t *testing.T) {
	var errOut bytes.Buffer
	cfg := writeConfig(t, "auth:\n  mode: oidc\n")
	if code := run(context.Background(), []string{"serve", "-config", cfg}, noEnv, nil, io.Discard, &errOut); code != 1 || !strings.Contains(errOut.String(), "auth.mode") {
		t.Errorf("code %d, stderr %q", code, errOut.String())
	}
	if code := run(context.Background(), []string{"serve", "-config", filepath.Join(t.TempDir(), "absent.yaml")}, noEnv, nil, io.Discard, &errOut); code != 1 {
		t.Errorf("missing file: code %d", code)
	}
}

func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func TestServeHealthzAndShutdown(t *testing.T) {
	addr := freeAddr(t)
	dir := t.TempDir()
	cfg := writeConfig(t, "server:\n  listen: "+addr+"\n  data_dir: "+filepath.ToSlash(filepath.Join(dir, "data"))+"\nauth:\n  mode: local\n")
	env := map[string]string{"KONCIERGE_BOOTSTRAP_PASSWORD": "a-long-enough-pw"}
	getenv := func(k string) string { return env[k] }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() {
		done <- run(ctx, []string{"serve", "-config", cfg, "-log-format", "json"}, getenv, nil, io.Discard, io.Discard)
	}()

	// Connections are closed after each request: a keep-alive connection
	// that the client opened but never used would hold Shutdown for 5 s.
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	// The server answers once its store is open and its first account made (an argon2 hash,
	// slow on a loaded machine): the wait lasts as long as the run does, and ends, as a
	// failure, with it.
	var resp *http.Response
	var err error
	for {
		resp, err = client.Get(fmt.Sprintf("http://%s/healthz", addr))
		if err == nil {
			break
		}
		select {
		case code := <-done:
			t.Fatalf("serve ended with code %d before it answered: %v", code, err)
		case <-time.After(20 * time.Millisecond):
		}
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("healthz status %d", resp.StatusCode)
	}
	// The bootstrap created the admin operator; the API requires a login.
	resp, err = client.Get(fmt.Sprintf("http://%s/api/v1/audit", addr))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("audit without session: %d", resp.StatusCode)
	}
	req, _ := http.NewRequest("POST", fmt.Sprintf("http://%s/api/v1/login", addr), strings.NewReader(`{"name":"admin","password":"a-long-enough-pw"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"role":"operator"`) {
		t.Errorf("login as admin: %d %s", resp.StatusCode, body)
	}
	// The embedded interface answers on the root, and on any application route.
	for _, p := range []string{"/", "/c/banc"} {
		resp, err = client.Get(fmt.Sprintf("http://%s%s", addr, p))
		if err != nil {
			t.Fatal(err)
		}
		body, _ = io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Type"), "text/html") || !strings.Contains(string(body), "<title>Koncierge") {
			t.Errorf("UI on %s: %d %s", p, resp.StatusCode, resp.Header.Get("Content-Type"))
		}
	}

	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("serve exit code %d", code)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("serve did not stop")
	}
	// A second start keeps the data and refuses the port already taken.
	l, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if code := run(context.Background(), []string{"serve", "-config", cfg}, getenv, nil, io.Discard, io.Discard); code != 1 {
		t.Errorf("port taken: exit code %d", code)
	}
}

func TestUserCommands(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	cfg := writeConfig(t, "server:\n  data_dir: "+filepath.ToSlash(dir)+"\nauth:\n  mode: local\n")
	env := map[string]string{}
	getenv := func(k string) string { return env[k] }
	runUser := func(stdin string, args ...string) (int, string, string) {
		var out, errOut bytes.Buffer
		code := run(ctx, append([]string{"user"}, args...), getenv, strings.NewReader(stdin), &out, &errOut)
		return code, out.String(), errOut.String()
	}
	if code, _, errOut := runUser("", "add", "alice", "-role", "operator", "-config", cfg); code != 1 || !strings.Contains(errOut, "KONCIERGE_PASSWORD") {
		t.Errorf("no password: %d %q", code, errOut)
	}
	if code, _, errOut := runUser("short\n", "add", "alice", "-role", "operator", "-config", cfg); code != 1 || !strings.Contains(errOut, "12 characters") {
		t.Errorf("short password: %d %q", code, errOut)
	}
	if code, _, errOut := runUser("a-long-enough-pw\n", "add", "alice", "-role", "operator", "-config", cfg); code != 0 {
		t.Fatalf("add from stdin: %d %q", code, errOut)
	}
	env["KONCIERGE_PASSWORD"] = "another-long-pw"
	if code, _, errOut := runUser("", "add", "-role", "reader", "-config", cfg, "bob"); code != 0 {
		t.Fatalf("add from the environment, name last: %d %q", code, errOut)
	}
	if code, _, errOut := runUser("", "add", "bob", "-role", "reader", "-config", cfg); code != 1 || !strings.Contains(errOut, "already exists") {
		t.Errorf("duplicate: %d %q", code, errOut)
	}
	if code, _, errOut := runUser("", "add", "bad name", "-role", "reader", "-config", cfg); code != 1 || !strings.Contains(errOut, "invalid account name") {
		t.Errorf("bad name: %d %q", code, errOut)
	}
	st, err := store.Open(ctx, dir, clock.Real{})
	if err != nil {
		t.Fatal(err)
	}
	for name, pw := range map[string]string{"alice": "a-long-enough-pw", "bob": "another-long-pw"} {
		u, err := st.User(ctx, name)
		if err != nil || u.Source != auth.SourceLocal {
			t.Fatalf("%s: %+v %v", name, u, err)
		}
		if ok, _ := auth.VerifyPassword(u.Password, pw); !ok {
			t.Errorf("%s: password does not match", name)
		}
	}
	if u, _ := st.User(ctx, "alice"); u.Role != "operator" {
		t.Errorf("alice role %q", u.Role)
	}
	// passwd: the sessions of the account end.
	for hash, user := range map[string]string{"h1": "alice", "h2": "alice", "h3": "bob"} {
		now := time.Now().UnixMilli()
		if err := st.CreateSession(ctx, store.Session{TokenHash: hash, User: user, CSRF: "c", CreatedMs: now, LastSeenMs: now, ExpiresMs: now + 3600_000}); err != nil {
			t.Fatal(err)
		}
	}
	st.SaveUser(ctx, store.User{Name: "dir", Role: "reader", Source: auth.SourceLDAP})
	st.Close()
	env["KONCIERGE_PASSWORD"] = "yet-another-long-pw"
	if code, _, errOut := runUser("", "passwd", "alice", "-config", cfg); code != 0 {
		t.Fatalf("passwd: %d %q", code, errOut)
	}
	if code, _, errOut := runUser("", "passwd", "nobody", "-config", cfg); code != 1 || !strings.Contains(errOut, "not found") {
		t.Errorf("passwd unknown: %d %q", code, errOut)
	}
	if code, _, errOut := runUser("", "passwd", "dir", "-config", cfg); code != 1 || !strings.Contains(errOut, "not a local account") {
		t.Errorf("passwd directory account: %d %q", code, errOut)
	}
	st, _ = store.Open(ctx, dir, clock.Real{})
	defer st.Close()
	u, _ := st.User(ctx, "alice")
	if ok, _ := auth.VerifyPassword(u.Password, "yet-another-long-pw"); !ok {
		t.Error("new password does not match")
	}
	for hash, want := range map[string]bool{"h1": false, "h2": false, "h3": true} {
		if _, err := st.SessionByHash(ctx, hash); (err == nil) != want {
			t.Errorf("session %s present=%v, want %v", hash, err == nil, want)
		}
	}
	code, out, errOut := runUser("", "list", "-config", cfg)
	if code != 0 {
		t.Fatalf("list: %d %q", code, errOut)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[0], "NAME") || !strings.HasPrefix(lines[1], "alice") || !strings.Contains(lines[1], "operator") || !strings.Contains(lines[3], "ldap") {
		t.Errorf("list:\n%s", out)
	}
	entries, _ := st.Audits(ctx, 10, 0)
	actions := map[string]int{}
	for _, a := range entries {
		actions[a.Action]++
	}
	if actions["user.add"] != 2 || actions["user.passwd"] != 1 || entries[0].Actor != "cli" {
		t.Errorf("audit: %v %+v", actions, entries)
	}
}

// revoke ends the sessions and the tokens of one account, a directory one
// included, and leaves the others alone.
func TestUserRevoke(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	cfg := writeConfig(t, "server:\n  data_dir: "+filepath.ToSlash(dir)+"\nauth:\n  mode: local\n")
	runUser := func(args ...string) (int, string, string) {
		var out, errOut bytes.Buffer
		code := run(ctx, append([]string{"user"}, args...), noEnv, strings.NewReader(""), &out, &errOut)
		return code, out.String(), errOut.String()
	}
	if code, _, errOut := runUser("revoke", "-config", cfg); code != 2 || !strings.Contains(errOut, "name is required") {
		t.Errorf("no name: %d %q", code, errOut)
	}
	st, err := store.Open(ctx, dir, clock.Real{})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UnixMilli()
	for _, name := range []string{"gone", "stays"} {
		if err := st.SaveUser(ctx, store.User{Name: name, Role: "reader", Source: auth.SourceLDAP}); err != nil {
			t.Fatal(err)
		}
		if err := st.CreateSession(ctx, store.Session{TokenHash: "s-" + name, User: name, CSRF: "c", CreatedMs: now, LastSeenMs: now, ExpiresMs: now + 3600_000}); err != nil {
			t.Fatal(err)
		}
		if _, err := st.CreateToken(ctx, store.Token{Hash: "t-" + name, User: name, Name: "claude", CreatedMs: now, ExpiresMs: now + 3600_000}); err != nil {
			t.Fatal(err)
		}
	}
	st.Close()
	if code, out, errOut := runUser("revoke", "gone", "-config", cfg); code != 0 || !strings.Contains(out, "gone") {
		t.Fatalf("revoke: %d %q %q", code, out, errOut)
	}
	if code, _, errOut := runUser("revoke", "nobody", "-config", cfg); code != 1 || !strings.Contains(errOut, "not found") {
		t.Errorf("revoke unknown: %d %q", code, errOut)
	}
	st, _ = store.Open(ctx, dir, clock.Real{})
	defer st.Close()
	for name, want := range map[string]bool{"gone": false, "stays": true} {
		if _, err := st.SessionByHash(ctx, "s-"+name); (err == nil) != want {
			t.Errorf("session of %s present=%v, want %v", name, err == nil, want)
		}
		if _, err := st.TokenByHash(ctx, "t-"+name); (err == nil) != want {
			t.Errorf("token of %s present=%v, want %v", name, err == nil, want)
		}
	}
	if _, err := st.User(ctx, "gone"); err != nil {
		t.Errorf("the account itself went: %v", err)
	}
	entries, _ := st.Audits(ctx, 10, 0)
	if len(entries) == 0 || entries[0].Action != "user.revoke" || entries[0].Target != "gone" || entries[0].Actor != "cli" {
		t.Errorf("audit: %+v", entries)
	}
}

// A request still running at the end of the grace period is cut: the stop
// succeeds instead of failing with the deadline.
func TestServeShutdownCutsSlowRequests(t *testing.T) {
	grace := shutdownGrace
	shutdownGrace = 200 * time.Millisecond
	t.Cleanup(func() { shutdownGrace = grace })
	addr := freeAddr(t)
	cfg, err := config.Parse([]byte("server:\n  listen: " + addr + "\n  data_dir: " + filepath.ToSlash(t.TempDir()) + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	slow := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "", slow) }()
	go func() {
		for i := 0; i < 100; i++ {
			resp, err := http.Get("http://" + addr + "/slow")
			if err == nil {
				resp.Body.Close()
				return
			}
			select {
			case <-started:
				return
			default:
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("the slow request never arrived")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("serve: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("serve did not stop")
	}
}

// An unknown log level or format is refused, not silently mapped to info or
// text.
func TestServeRejectsUnknownLogFlags(t *testing.T) {
	cfg := writeConfig(t, "")
	for _, tc := range []struct{ flag, value, want string }{
		{"-log-level", "verbose", "debug, info, warn, error"},
		{"-log-format", "yaml", "text or json"},
	} {
		var errOut bytes.Buffer
		if code := run(context.Background(), []string{"serve", "-config", cfg, tc.flag, tc.value}, noEnv, nil, io.Discard, &errOut); code != 2 || !strings.Contains(errOut.String(), tc.want) {
			t.Errorf("%s %s: code %d, stderr %q", tc.flag, tc.value, code, errOut.String())
		}
	}
}

// A data directory with almost no room left: Koncierge does not start (no history to serve), and says that the
// disk is full, how much is left and what to do, not the code of the database.
func TestServeSaysTheDiskIsFull(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("a directory closed to its owner is still open to root")
	}
	data := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(data, 0o000); err != nil { // the databases cannot be created: as the full disk refuses them
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(data, 0o750) })
	cfg := writeConfig(t, "server:\n  listen: "+freeAddr(t)+"\n  data_dir: "+filepath.ToSlash(data)+"\nauth:\n  mode: none\n")
	serveWith := func(free uint64) (int, string) {
		freeSpaceOf = func(string) (uint64, bool) { return free, true }
		t.Cleanup(func() { freeSpaceOf = store.FreeSpace })
		var out bytes.Buffer
		code := run(context.Background(), []string{"serve", "-config", cfg}, noEnv, nil, &out, io.Discard)
		return code, out.String()
	}
	code, out := serveWith(4 << 10)
	for _, want := range []string{"disk of data_dir", "is full", "4.0 KiB left", "free some space"} {
		if code != 1 || !strings.Contains(out, want) {
			t.Errorf("room 4 KiB: code %d, the message lacks %q: %s", code, want, out)
		}
	}
	// With room, the failure is not the disk's: the message is the error as it was.
	code, out = serveWith(64 << 20)
	if code != 1 || strings.Contains(out, "is full") || !strings.Contains(out, "fatal") {
		t.Errorf("room 64 MiB: code %d: %s", code, out)
	}
}
