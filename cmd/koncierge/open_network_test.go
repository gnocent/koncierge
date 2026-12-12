package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koncierge/internal/config"
)

// openNetworkConfig is a configuration with a simulated cluster, the listen address and
// the lines of the auth section given.
func openNetworkConfig(t *testing.T, listen, auth string) string {
	t.Helper()
	return writeConfig(t, "server:\n  listen: "+listen+"\n  data_dir: "+filepath.ToSlash(filepath.Join(t.TempDir(), "data"))+"\n"+auth+"clusters:\n  - {id: s, sim: small}\n")
}

// runServe starts serve on the configuration and stops it once it answers; it returns the
// code and what it wrote, or the code and what it wrote at once when it refuses.
func runServe(t *testing.T, cfg, healthz string) (int, string, string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out, errs bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- run(ctx, []string{"serve", "-config", cfg}, noEnv, nil, &out, &errs)
	}()
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 2 * time.Second}
	for {
		select {
		case code := <-done:
			return code, out.String(), errs.String()
		case <-time.After(20 * time.Millisecond):
		}
		resp, err := client.Get("http://" + healthz + "/healthz")
		if err != nil {
			continue
		}
		resp.Body.Close()
		cancel()
		return <-done, out.String(), errs.String()
	}
}

func portOf(t *testing.T) string {
	t.Helper()
	_, port, err := net.SplitHostPort(freeAddr(t))
	if err != nil {
		t.Fatal(err)
	}
	return port
}

func TestServeRefusesAuthNoneOutsideTheMachine(t *testing.T) {
	port := portOf(t)
	cfg := openNetworkConfig(t, "0.0.0.0:"+port, "auth:\n  mode: none\n")
	code, out, errs := runServe(t, cfg, "127.0.0.1:"+port)
	if code != 1 {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out, errs)
	}
	for _, want := range []string{"auth.mode none", "0.0.0.0:" + port, "auth.mode local or ldap", "listen on 127.0.0.1", "auth.allow_unauthenticated_network: true"} {
		if !strings.Contains(errs, want) {
			t.Errorf("the refusal does not say %q: %q", want, errs)
		}
	}
	// Nothing was opened: the refusal comes before the data directory.
	if _, err := os.Stat(filepath.Join(filepath.Dir(cfg), "data")); err == nil {
		t.Error("the data directory was made")
	}
}

// Without an auth section the mode is none: the same refusal.
func TestServeRefusesWithoutAuthSection(t *testing.T) {
	port := portOf(t)
	code, _, errs := runServe(t, openNetworkConfig(t, ":"+port, ""), "127.0.0.1:"+port)
	if code != 1 || !strings.Contains(errs, "auth.allow_unauthenticated_network") {
		t.Errorf("code %d, stderr %q", code, errs)
	}
}

func TestServeStartsAuthNoneOnLoopbackWithoutWarning(t *testing.T) {
	port := portOf(t)
	code, out, errs := runServe(t, openNetworkConfig(t, "127.0.0.1:"+port, "auth:\n  mode: none\n"), "127.0.0.1:"+port)
	if code != 0 || strings.Contains(out+errs, "outside this machine") {
		t.Errorf("code %d, stdout %q, stderr %q", code, out, errs)
	}
}

func TestServeStartsWithTheKeyAndWarns(t *testing.T) {
	port := portOf(t)
	cfg := openNetworkConfig(t, "0.0.0.0:"+port, "auth:\n  mode: none\n  allow_unauthenticated_network: true\n")
	code, out, errs := runServe(t, cfg, "127.0.0.1:"+port)
	if code != 0 || errs != "" {
		t.Fatalf("code %d, stderr %q", code, errs)
	}
	if !strings.Contains(out, "level=WARN") || !strings.Contains(out, "auth.mode none listens on 0.0.0.0:"+port) {
		t.Errorf("no warning: %q", out)
	}
}

func TestServeStartsOutsideTheMachineWithAnAuthentication(t *testing.T) {
	port := portOf(t)
	env := map[string]string{"KONCIERGE_BOOTSTRAP_PASSWORD": "a-long-enough-pw"}
	cfg := openNetworkConfig(t, "0.0.0.0:"+port, "auth:\n  mode: local\n")
	ctx, cancel := context.WithCancel(context.Background())
	var out bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- run(ctx, []string{"serve", "-config", cfg}, func(k string) string { return env[k] }, nil, &out, io.Discard)
	}()
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	for {
		select {
		case code := <-done:
			t.Fatalf("serve ended with code %d: %s", code, out.String())
		case <-time.After(20 * time.Millisecond):
		}
		if resp, err := client.Get("http://127.0.0.1:" + port + "/healthz"); err == nil {
			resp.Body.Close()
			break
		}
	}
	cancel()
	if code := <-done; code != 0 || strings.Contains(out.String(), "auth.mode none") {
		t.Errorf("code %d: %s", code, out.String())
	}
}

func mentions(out, want string) bool { return want != "" && strings.Contains(out, want) }

func TestCheckSaysTheSameThing(t *testing.T) {
	for name, tc := range map[string]struct {
		listen, auth string
		code         int
		stdout, err  string
	}{
		"refused":   {"0.0.0.0:8080", "auth:\n  mode: none\n", 1, "", "auth.allow_unauthenticated_network: true"},
		"warned":    {"0.0.0.0:8080", "auth:\n  mode: none\n  allow_unauthenticated_network: true\n", 0, "warning: auth.mode none listens on 0.0.0.0:8080", ""},
		"local":     {"127.0.0.1:8080", "auth:\n  mode: none\n", 0, "", ""},
		"with auth": {"0.0.0.0:8080", "auth:\n  mode: local\n", 0, "", ""},
	} {
		var out, errs bytes.Buffer
		code := run(context.Background(), []string{"check", "-config", openNetworkConfig(t, tc.listen, tc.auth)}, noEnv, nil, &out, &errs)
		if code != tc.code || mentions(out.String(), tc.stdout) != (tc.stdout != "") || mentions(errs.String(), tc.err) != (tc.err != "") {
			t.Errorf("%s: code %d, stdout %q, stderr %q", name, code, out.String(), errs.String())
		}
		// Whatever is not wanted, nothing about the listen address is said.
		if (tc.stdout == "" && strings.Contains(out.String(), "outside this machine")) || (tc.err == "" && strings.Contains(errs.String(), "outside this machine")) {
			t.Errorf("%s: says too much: %q %q", name, out.String(), errs.String())
		}
	}
}

// Every demonstration configuration of the repository loads, and none is refused by serve
// for listening outside this machine without authentication. Like the scripts, the test
// puts a real file where a configuration names the key of the assistant (KEYFILE) and a
// temporary directory of the demo.
func TestDemoConfigurationsStart(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "recette", "demo-*.yaml"))
	if err != nil || len(files) < 10 {
		t.Fatalf("demo configurations not found: %v %v", files, err)
	}
	work := t.TempDir()
	secret := filepath.Join(work, "secret")
	if err := os.WriteFile(secret, []byte("0123456789abcdef0123456789abcdef\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		name := strings.TrimSuffix(filepath.Base(f), ".yaml")
		dir := filepath.Join(work, name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "hash.key"), []byte("0123456789abcdef0123456789abcdef\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		// The folder of the secrets that a configuration declares (server.secrets_dir), which its script
		// creates and fills with fake files.
		if err := os.MkdirAll(filepath.Join(dir, "secrets"), 0o700); err != nil {
			t.Fatal(err)
		}
		for _, n := range []string{"hash.key", "lyon.pw"} {
			if err := os.WriteFile(filepath.Join(dir, "secrets", n), []byte("0123456789abcdef0123456789abcdef\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		body := strings.ReplaceAll(string(src), "KEYFILE", secret)
		body = strings.ReplaceAll(body, "/tmp/koncierge-"+name, dir)
		path := filepath.Join(dir, "koncierge.yaml")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := config.Load(path)
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		if cfg.OpenToNetwork() && !cfg.Auth.AllowUnauthenticatedNetwork {
			t.Errorf("%s: auth.mode none on %s would be refused", f, cfg.Server.Listen)
		}
	}
}
