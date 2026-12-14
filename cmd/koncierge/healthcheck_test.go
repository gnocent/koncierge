package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koncierge/internal/config"
)

func runHealthcheck(t *testing.T, url string) (int, string) {
	t.Helper()
	var errOut bytes.Buffer
	code := run(context.Background(), []string{"healthcheck", "-url", url}, noEnv, nil, &bytes.Buffer{}, &errOut)
	return code, errOut.String()
}

func TestHealthcheckAnswers(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		code   int
		want   string
	}{
		{"ok", 200, `{"status":"ok","version":"x"}`, 0, ""},
		{"unavailable", 503, `{"status":"ok"}`, 1, "503"},
		{"other status", 200, `{"status":"starting"}`, 1, "starting"},
		{"not json", 200, `hello`, 1, "unreadable"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(c.status)
				w.Write([]byte(c.body))
			}))
			defer srv.Close()
			code, msg := runHealthcheck(t, srv.URL)
			if code != c.code || !strings.Contains(msg, c.want) || (c.code == 1 && msg == "") {
				t.Errorf("code %d, stderr %q", code, msg)
			}
		})
	}
}

func TestHealthcheckTLSNotVerified(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":"ok"}`))
	}))
	defer srv.Close()
	if code, msg := runHealthcheck(t, srv.URL); code != 0 {
		t.Errorf("code %d, stderr %q", code, msg)
	}
}

func TestHealthcheckClosedAddress(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	if code, msg := runHealthcheck(t, url); code != 1 || msg == "" {
		t.Errorf("code %d, stderr %q", code, msg)
	}
}

func TestHealthURL(t *testing.T) {
	tlsOn := config.ServerTLS{CertFile: "c.pem", KeyFile: "k.pem"}
	cases := []struct {
		listen string
		tls    config.ServerTLS
		want   string
	}{
		{"0.0.0.0:8090", config.ServerTLS{}, "http://127.0.0.1:8090/healthz"},
		{"[::]:8090", config.ServerTLS{}, "http://127.0.0.1:8090/healthz"},
		{":8090", config.ServerTLS{}, "http://127.0.0.1:8090/healthz"},
		{"10.1.2.3:9000", config.ServerTLS{}, "http://10.1.2.3:9000/healthz"},
		{"localhost:8090", tlsOn, "https://localhost:8090/healthz"},
		{"0.0.0.0:8443", tlsOn, "https://127.0.0.1:8443/healthz"},
	}
	for _, c := range cases {
		got, err := healthURL(config.Server{Listen: c.listen, TLS: c.tls})
		if err != nil || got != c.want {
			t.Errorf("%s: %q, %v; want %q", c.listen, got, err, c.want)
		}
	}
	if _, err := healthURL(config.Server{Listen: "nonsense"}); err == nil {
		t.Error("listen without port accepted")
	}
}

func runWithConfig(t *testing.T, yaml string) (int, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "k.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	var errOut bytes.Buffer
	code := run(context.Background(), []string{"healthcheck", "-config", path}, noEnv, nil, &bytes.Buffer{}, &errOut)
	return code, errOut.String()
}

func okServer() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":"ok"}`))
	}))
}

func TestHealthcheckThroughConfig(t *testing.T) {
	srv := okServer()
	listen := strings.TrimPrefix(srv.URL, "http://")
	if code, msg := runWithConfig(t, "server:\n  listen: \""+listen+"\"\n"); code != 0 {
		t.Errorf("running: code %d, stderr %q", code, msg)
	}
	srv.Close()
	if code, msg := runWithConfig(t, "server:\n  listen: \""+listen+"\"\n"); code != 1 || msg == "" {
		t.Errorf("stopped: code %d, stderr %q", code, msg)
	}
}

func TestHealthcheckIgnoresRestOfFile(t *testing.T) {
	srv := okServer()
	defer srv.Close()
	listen := strings.TrimPrefix(srv.URL, "http://")
	yaml := "server:\n  listen: \"" + listen + "\"\nauth:\n  mode: ldap\n  ldap:\n    bind_password_file: /nonexistent/secret\nunknown_key: 1\n"
	if code, msg := runWithConfig(t, yaml); code != 0 {
		t.Errorf("code %d, stderr %q", code, msg)
	}
}

func TestHealthcheckConfigErrors(t *testing.T) {
	if code, msg := runWithConfig(t, "server: [unclosed"); code != 1 || msg == "" {
		t.Errorf("bad yaml: code %d, stderr %q", code, msg)
	}
	var errOut bytes.Buffer
	if code := run(context.Background(), []string{"healthcheck", "-config", filepath.Join(t.TempDir(), "absent.yaml")}, noEnv, nil, &bytes.Buffer{}, &errOut); code != 1 {
		t.Errorf("absent file: code %d", code)
	}
}

func TestReadServerListen(t *testing.T) {
	cases := []struct{ yaml, want string }{
		{"server:\n  listen: \"0.0.0.0:9123\"\n", "http://127.0.0.1:9123/healthz"},
		{"server:\n  listen: \":9123\"\n", "http://127.0.0.1:9123/healthz"},
		{"auth:\n  mode: none\n", "http://127.0.0.1:8090/healthz"},
		{"server:\n  listen: \"0.0.0.0:8443\"\n  tls:\n    cert_file: c.pem\n    key_file: k.pem\n", "https://127.0.0.1:8443/healthz"},
	}
	for _, c := range cases {
		path := filepath.Join(t.TempDir(), "k.yaml")
		os.WriteFile(path, []byte(c.yaml), 0o600)
		s, err := readServer(path)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := healthURL(s); err != nil || got != c.want {
			t.Errorf("%q: %q, %v; want %q", c.yaml, got, err, c.want)
		}
	}
}

func TestHealthcheckRedirectIsNotHealthy(t *testing.T) {
	target := okServer()
	defer target.Close()
	srv := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusFound))
	defer srv.Close()
	if code, msg := runHealthcheck(t, srv.URL); code != 1 || !strings.Contains(msg, "302") {
		t.Errorf("code %d, stderr %q", code, msg)
	}
}

func TestIsLoopbackURL(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://127.0.0.1:8090/healthz": true,
		"https://localhost/healthz":      true,
		"https://[::1]:8443/healthz":     true,
		"https://10.1.2.3:8090/healthz":  false,
		"https://kafka.example.com/h":    false,
		"::bad url":                      false,
	} {
		if got := isLoopbackURL(raw); got != want {
			t.Errorf("%s: %v, want %v", raw, got, want)
		}
	}
}
