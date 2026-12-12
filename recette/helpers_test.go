//go:build bench

package recette

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var (
	binary    string
	bootstrap = env("KC_BOOTSTRAP", "localhost:29092")
	ldapURL   = env("KC_LDAP", "ldap://127.0.0.1:1389")
)

func env(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

// TestMain builds the binary once.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "koncierge-recette")
	if err != nil {
		panic(err)
	}
	binary = filepath.Join(dir, "koncierge")
	build := exec.Command("go", "build", "-o", binary, "../cmd/koncierge")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "build:", err)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// benchCluster is the YAML of the bench cluster with its machines named.
func benchCluster(id string) string {
	return fmt.Sprintf(`  - id: %s
    name: %s
    bootstrap: [%s]
    hosts:
      map: {1: kafka-a, 2: kafka-a, 3: kafka-a, 4: kafka-a, 5: kafka-b, 6: kafka-b, 7: kafka-b, 8: kafka-b, 9: kafka-c, 10: kafka-c, 11: kafka-c, 12: kafka-c}
`, id, strings.ToUpper(id[:1])+id[1:], bootstrap)
}

// ldapAuth is the YAML of the bench directory.
func ldapAuth() string {
	return fmt.Sprintf(`auth:
  mode: ldap
  ldap:
    url: %s
    bind_dn: cn=koncierge,ou=services,dc=banc,dc=local
    bind_password: koncierge-banc
    user_base_dn: ou=people,dc=banc,dc=local
    group_base_dn: ou=groups,dc=banc,dc=local
    operator_groups: ["cn=koncierge-operators,ou=groups,dc=banc,dc=local"]
    reader_groups: ["cn=koncierge-readers,ou=groups,dc=banc,dc=local"]
`, ldapURL)
}

// server is a running koncierge with its own data directory.
type server struct {
	t       *testing.T
	addr    string
	dataDir string
	path    string
	cmd     *exec.Cmd
	log     *bytes.Buffer
}

// start runs the binary with the given auth block and clusters YAML. env
// adds environment variables (KONCIERGE_BOOTSTRAP_PASSWORD=...).
func start(t *testing.T, authYAML, clustersYAML string, env ...string) *server {
	t.Helper()
	dir := t.TempDir()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	cfg := fmt.Sprintf("server:\n  listen: %s\n  data_dir: %s\n%sclusters:\n%s", addr, filepath.ToSlash(filepath.Join(dir, "data")), authYAML, clustersYAML)
	path := filepath.Join(dir, "koncierge.yaml")
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	return launch(t, path, addr, filepath.Join(dir, "data"), env...)
}

// restart kills the server, as a crash would, and starts it on the same data.
func (s *server) restart() *server {
	s.t.Helper()
	s.cmd.Process.Kill()
	s.cmd.Wait()
	return launch(s.t, s.path, s.addr, s.dataDir)
}

// launch runs the binary on a configuration.
func launch(t *testing.T, path, addr, dataDir string, env ...string) *server {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, binary, "serve", "-config", path)
	cmd.Env = append(os.Environ(), env...)
	logBuf := &bytes.Buffer{}
	cmd.Stdout, cmd.Stderr = logBuf, logBuf
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	s := &server{t: t, addr: addr, dataDir: dataDir, path: path, cmd: cmd, log: logBuf}
	t.Cleanup(func() {
		cancel()
		cmd.Wait()
		if t.Failed() {
			t.Logf("server log:\n%s", logBuf.String())
		}
	})
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if resp, err := http.Get("http://" + addr + "/healthz"); err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				return s
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("server did not come up:\n%s", logBuf.String())
	return nil
}

// client is an API client with its own cookie jar.
type client struct {
	t    *testing.T
	s    *server
	http *http.Client
	csrf string
}

func (s *server) client() *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: s.t, s: s, http: &http.Client{Jar: jar, Timeout: 30 * time.Second}}
}

// do sends a request; a JSON body is encoded and the CSRF token added.
func (c *client) do(method, path string, body any) (int, []byte) {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			c.t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, "http://"+c.s.addr+path, rd)
	if err != nil {
		c.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	} else if method != http.MethodGet && method != http.MethodHead {
		req.Header.Set("X-Requested-With", "koncierge")
	}
	if c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

// get decodes a JSON response into v and returns the status.
func (c *client) get(path string, v any) int {
	c.t.Helper()
	status, b := c.do(http.MethodGet, path, nil)
	if v != nil && status == 200 {
		if err := json.Unmarshal(b, v); err != nil {
			c.t.Fatalf("GET %s: %v: %s", path, err, b)
		}
	}
	return status
}

// login opens a session and keeps the CSRF token; it returns the status
// and the role.
func (c *client) login(name, password string) (int, string) {
	c.t.Helper()
	status, b := c.do(http.MethodPost, "/api/v1/login", map[string]string{"name": name, "password": password})
	var info struct {
		Role string `json:"role"`
		CSRF string `json:"csrf"`
	}
	if status == 200 {
		if err := json.Unmarshal(b, &info); err != nil {
			c.t.Fatalf("login: %v: %s", err, b)
		}
		c.csrf = info.CSRF
	}
	return status, info.Role
}
