package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

var t0 = time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)

const testPassword = "a-long-enough-pw"

type env struct {
	t   *testing.T
	srv *Server
	st  *store.Store
	clk *clock.Manual
}

func authConfig(mode string) config.Auth {
	return config.Auth{Mode: mode, Session: config.Session{Idle: 12 * time.Hour, Max: 7 * 24 * time.Hour}}
}

// newEnv builds a server with a store and an authentication service of the
// given configuration; o.UI and o.TLS are honoured.
func newEnv(t *testing.T, cfg config.Auth, o Options) *env {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewManual(t0)
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	o.Log, o.Clock, o.Store = log, clk, st
	o.Auth = auth.New(cfg, st, clk, log, o.TLS)
	return &env{t: t, st: st, clk: clk, srv: New(o)}
}

func localEnv(t *testing.T) *env { return newEnv(t, authConfig(auth.ModeLocal), Options{}) }

// addLocal creates a local account.
func (e *env) addLocal(name string, role auth.Role) {
	e.t.Helper()
	h, err := auth.HashPassword(testPassword)
	if err != nil {
		e.t.Fatal(err)
	}
	if err := e.st.CreateUser(context.Background(), store.User{Name: name, Role: string(role), Source: auth.SourceLocal, Password: h}); err != nil {
		e.t.Fatal(err)
	}
}

type call struct {
	method, path, body string
	cookie             *http.Cookie
	csrf               string
	// header replaces the headers that the UI sends with a state-changing
	// request (JSON content type, X-Requested-With) when not nil.
	header map[string]string
	addr   string // client address (default 10.0.0.9)
	ctx    context.Context
}

func (e *env) do(c call) *httptest.ResponseRecorder {
	req := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
	req.RemoteAddr = "10.0.0.9:1234"
	if c.addr != "" {
		req.RemoteAddr = c.addr + ":1234"
	}
	if c.ctx != nil {
		req = req.WithContext(c.ctx)
	}
	if c.header == nil && c.method != "GET" {
		c.header = map[string]string{"Content-Type": "application/json", "X-Requested-With": RequestedWith}
	}
	for k, v := range c.header {
		req.Header.Set(k, v)
	}
	if c.cookie != nil {
		req.AddCookie(c.cookie)
	}
	if c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	rec := httptest.NewRecorder()
	e.srv.ServeHTTP(rec, req)
	return rec
}

func (e *env) login(name, pw string) (*http.Cookie, string, int) {
	rec := e.do(call{method: "POST", path: "/api/v1/login", body: `{"name":"` + name + `","password":"` + pw + `"}`})
	var info SessionInfo
	json.Unmarshal(rec.Body.Bytes(), &info)
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.CookieName {
			return c, info.CSRF, rec.Code
		}
	}
	return nil, "", rec.Code
}

func (e *env) session(cookie *http.Cookie) SessionInfo {
	var info SessionInfo
	rec := e.do(call{method: "GET", path: "/api/v1/session", cookie: cookie})
	if rec.Code != 200 {
		e.t.Fatalf("session: %d %s", rec.Code, rec.Body.String())
	}
	json.Unmarshal(rec.Body.Bytes(), &info)
	return info
}

func TestHealthz(t *testing.T) {
	clk := clock.NewManual(t0)
	srv := New(Options{Clock: clk})
	clk.Advance(90 * time.Second)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	var got healthz
	json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != 200 || got.Status != "ok" || got.Uptime != "1m30s" || got.Version != "dev" {
		t.Errorf("%d %+v", rec.Code, got)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control %q", cc)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Errorf("security headers: %v", rec.Header())
	}
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/healthz", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /healthz: %d", rec.Code)
	}
}

func TestOpenAPIServed(t *testing.T) {
	srv := New(Options{})
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/openapi.yaml", nil))
	if rec.Code != 200 || !strings.HasPrefix(rec.Body.String(), "openapi: 3.0") || !strings.Contains(rec.Header().Get("Content-Type"), "yaml") {
		t.Errorf("%d %s %s", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String()[:40])
	}
}

// Mode none: everybody is an anonymous operator, without session or CSRF
// token; the session says so for the banner; the login is refused.
func TestModeNone(t *testing.T) {
	e := newEnv(t, authConfig(auth.ModeNone), Options{})
	info := e.session(nil)
	if info.Mode != "none" || !info.Authenticated || info.User != "anonymous" || info.Role != auth.RoleOperator || info.CSRF != "" || info.Prefs != nil || info.Version != "dev" {
		t.Errorf("session: %+v", info)
	}
	if rec := e.do(call{method: "GET", path: "/api/v1/audit"}); rec.Code != 200 {
		t.Errorf("operator route: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.do(call{method: "POST", path: "/api/v1/login", body: `{"name":"a","password":"b"}`}); rec.Code != 400 || !strings.Contains(rec.Body.String(), "no_auth") {
		t.Errorf("login: %d %s", rec.Code, rec.Body.String())
	}
	// Preferences stay in the browser.
	if rec := e.do(call{method: "PUT", path: "/api/v1/me/prefs", body: `{"lang":"fr","theme":"dark"}`}); rec.Code != 204 {
		t.Errorf("prefs: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.do(call{method: "GET", path: "/api/v1/me/prefs"}); rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != "{}" {
		t.Errorf("prefs: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.do(call{method: "PUT", path: "/api/v1/me/password", body: `{"old":"x","new":"a-long-enough-pw"}`}); rec.Code != 400 || !strings.Contains(rec.Body.String(), "not_local") {
		t.Errorf("password: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.do(call{method: "POST", path: "/api/v1/logout"}); rec.Code != 204 {
		t.Errorf("logout: %d", rec.Code)
	}
	// Without an authentication service at all (tests of other packages).
	bare := New(Options{Clock: clock.NewManual(t0)})
	rec := httptest.NewRecorder()
	bare.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/session", nil))
	var info2 SessionInfo
	json.Unmarshal(rec.Body.Bytes(), &info2)
	if rec.Code != 200 || info2.Mode != "none" || !info2.Authenticated || info2.Role != auth.RoleOperator {
		t.Errorf("bare session: %d %+v", rec.Code, info2)
	}
}

func TestLocalAuthentication(t *testing.T) {
	e := localEnv(t)
	e.addLocal("alice", auth.RoleOperator)
	e.addLocal("bob", auth.RoleReader)
	if info := e.session(nil); info.Mode != "local" || info.Authenticated || info.User != "" {
		t.Errorf("anonymous session: %+v", info)
	}
	for _, path := range []string{"/api/v1/audit", "/api/v1/me/prefs"} {
		if rec := e.do(call{method: "GET", path: path}); rec.Code != 401 || !strings.Contains(rec.Body.String(), "unauthenticated") {
			t.Errorf("unauthenticated %s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
	if _, _, code := e.login("alice", "wrong-password!"); code != 401 {
		t.Errorf("wrong password: %d", code)
	}
	if rec := e.do(call{method: "POST", path: "/api/v1/login", body: `{"name":"alice","password":"x","extra":1}`}); rec.Code != 400 {
		t.Errorf("unknown field: %d", rec.Code)
	}
	cookie, csrf, code := e.login("alice", testPassword)
	if code != 200 || cookie == nil || csrf == "" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Secure {
		t.Fatalf("login: %d %+v", code, cookie)
	}
	info := e.session(cookie)
	if !info.Authenticated || info.User != "alice" || info.Role != auth.RoleOperator || info.CSRF != csrf || info.Prefs != nil {
		t.Errorf("session: %+v", info)
	}
	if rec := e.do(call{method: "GET", path: "/api/v1/audit", cookie: cookie}); rec.Code != 200 {
		t.Errorf("authenticated read: %d", rec.Code)
	}
	// State-changing requests need the CSRF token.
	prefs := `{"lang":"fr","theme":"dark"}`
	if rec := e.do(call{method: "PUT", path: "/api/v1/me/prefs", body: prefs, cookie: cookie}); rec.Code != 403 || !strings.Contains(rec.Body.String(), `"csrf"`) {
		t.Errorf("no CSRF token: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.do(call{method: "PUT", path: "/api/v1/me/prefs", body: prefs, cookie: cookie, csrf: "forged"}); rec.Code != 403 {
		t.Errorf("forged CSRF token: %d", rec.Code)
	}
	if rec := e.do(call{method: "PUT", path: "/api/v1/me/prefs", body: prefs, cookie: cookie, csrf: csrf}); rec.Code != 204 {
		t.Errorf("with CSRF token: %d %s", rec.Code, rec.Body.String())
	}
	// A reader reads but does not operate.
	rc, rcsrf, _ := e.login("bob", testPassword)
	if rec := e.do(call{method: "GET", path: "/api/v1/me/prefs", cookie: rc}); rec.Code != 200 {
		t.Errorf("reader read: %d", rec.Code)
	}
	if rec := e.do(call{method: "GET", path: "/api/v1/audit", cookie: rc}); rec.Code != 403 || !strings.Contains(rec.Body.String(), "forbidden") {
		t.Errorf("reader on an operator route: %d %s", rec.Code, rec.Body.String())
	}
	// Own password change.
	if rec := e.do(call{method: "PUT", path: "/api/v1/me/password", body: `{"old":"` + testPassword + `","new":"short"}`, cookie: rc, csrf: rcsrf}); rec.Code != 400 {
		t.Errorf("short password: %d", rec.Code)
	}
	if rec := e.do(call{method: "PUT", path: "/api/v1/me/password", body: `{"old":"wrong-password!","new":"another-long-pw"}`, cookie: rc, csrf: rcsrf}); rec.Code != 403 || !strings.Contains(rec.Body.String(), "invalid_credentials") {
		t.Errorf("wrong current password: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.do(call{method: "PUT", path: "/api/v1/me/password", body: `{"old":"` + testPassword + `","new":"another-long-pw"}`, cookie: rc, csrf: rcsrf}); rec.Code != 204 {
		t.Errorf("password change: %d %s", rec.Code, rec.Body.String())
	}
	if _, _, code := e.login("bob", "another-long-pw"); code != 200 {
		t.Errorf("login with the new password: %d", code)
	}
	// Logout invalidates the session.
	if rec := e.do(call{method: "POST", path: "/api/v1/logout", cookie: cookie, csrf: csrf}); rec.Code != 204 {
		t.Errorf("logout: %d", rec.Code)
	}
	if rec := e.do(call{method: "GET", path: "/api/v1/audit", cookie: cookie}); rec.Code != 401 {
		t.Errorf("after logout: %d", rec.Code)
	}
	// Audit trail, as an operator.
	cookie, _, _ = e.login("alice", testPassword)
	rec := e.do(call{method: "GET", path: "/api/v1/audit?limit=100", cookie: cookie})
	var entries []store.AuditEntry
	json.Unmarshal(rec.Body.Bytes(), &entries)
	actions := map[string]bool{}
	for _, a := range entries {
		actions[a.Action] = true
	}
	for _, want := range []string{"login", "login.failure", "user.password"} {
		if !actions[want] {
			t.Errorf("audit lacks %s: %v", want, actions)
		}
	}
	if entries[0].Action != "login" || entries[0].Actor != "alice" || entries[0].ID <= entries[1].ID {
		t.Errorf("latest entry: %+v", entries[0])
	}
	next := e.do(call{method: "GET", path: "/api/v1/audit?limit=2&before=" + jsonNum(entries[1].ID), cookie: cookie})
	var page []store.AuditEntry
	json.Unmarshal(next.Body.Bytes(), &page)
	if len(page) != 2 || page[0].ID != entries[2].ID {
		t.Errorf("paged audit: %+v", page)
	}
	for _, q := range []string{"limit=0", "limit=x", "before=-1", "before=x", "limit=1001"} {
		if rec := e.do(call{method: "GET", path: "/api/v1/audit?" + q, cookie: cookie}); rec.Code != 400 {
			t.Errorf("audit?%s: %d", q, rec.Code)
		}
	}
}

func jsonNum(n int64) string { b, _ := json.Marshal(n); return string(b) }

// Language and theme are stored with the account and come back with the
// session, in any browser.
func TestAccountPreferences(t *testing.T) {
	e := localEnv(t)
	e.addLocal("alice", auth.RoleReader)
	cookie, csrf, _ := e.login("alice", testPassword)
	for _, bad := range []string{`{"lang":"de","theme":"dark"}`, `{"lang":"fr","theme":"blue"}`, `{"colour":"red"}`} {
		if rec := e.do(call{method: "PUT", path: "/api/v1/me/prefs", body: bad, cookie: cookie, csrf: csrf}); rec.Code != 400 {
			t.Errorf("%s accepted: %d", bad, rec.Code)
		}
	}
	if rec := e.do(call{method: "PUT", path: "/api/v1/me/prefs", body: `{"lang":"en","theme":"dark"}`, cookie: cookie, csrf: csrf}); rec.Code != 204 {
		t.Fatalf("save prefs: %d %s", rec.Code, rec.Body.String())
	}
	other, _, _ := e.login("alice", testPassword) // another browser
	if info := e.session(other); info.Prefs == nil || info.Prefs.Lang != "en" || info.Prefs.Theme != "dark" {
		t.Errorf("prefs in the session: %+v", info.Prefs)
	}
	rec := e.do(call{method: "GET", path: "/api/v1/me/prefs", cookie: other})
	var p Prefs
	json.Unmarshal(rec.Body.Bytes(), &p)
	if rec.Code != 200 || p != (Prefs{Lang: "en", Theme: "dark"}) {
		t.Errorf("GET prefs: %d %+v", rec.Code, p)
	}
	// The tour seen is kept by a PUT that does not say it, and never goes back to false.
	if rec := e.do(call{method: "PUT", path: "/api/v1/me/prefs", body: `{"lang":"en","theme":"dark","tour_seen":true}`, cookie: cookie, csrf: csrf}); rec.Code != 204 {
		t.Fatalf("save tour seen: %d", rec.Code)
	}
	for _, body := range []string{`{"lang":"fr","theme":"light"}`, `{"lang":"fr","theme":"light","tour_seen":false}`} {
		if rec := e.do(call{method: "PUT", path: "/api/v1/me/prefs", body: body, cookie: cookie, csrf: csrf}); rec.Code != 204 {
			t.Fatalf("save %s: %d", body, rec.Code)
		}
		rec = e.do(call{method: "GET", path: "/api/v1/me/prefs", cookie: other})
		p = Prefs{}
		json.Unmarshal(rec.Body.Bytes(), &p)
		if p != (Prefs{Lang: "fr", Theme: "light", TourSeen: true}) {
			t.Errorf("after %s: %+v", body, p)
		}
	}
	if rec := e.do(call{method: "PUT", path: "/api/v1/me/prefs", body: `{"lang":"en","theme":"dark"}`, cookie: cookie, csrf: csrf}); rec.Code != 204 {
		t.Fatalf("restore prefs: %d", rec.Code)
	}
	// A PUT of the tour alone keeps the language and the theme; stored preferences that do not read fail the write, they are not erased.
	if rec := e.do(call{method: "PUT", path: "/api/v1/me/prefs", body: `{"tour_seen":true}`, cookie: cookie, csrf: csrf}); rec.Code != 204 {
		t.Fatalf("tour alone: %d", rec.Code)
	}
	rec = e.do(call{method: "GET", path: "/api/v1/me/prefs", cookie: other})
	p = Prefs{}
	json.Unmarshal(rec.Body.Bytes(), &p)
	if p != (Prefs{Lang: "en", Theme: "dark", TourSeen: true}) {
		t.Errorf("after the tour alone: %+v", p)
	}
	if err := e.st.SetUserPrefs(context.Background(), "alice", "{not json"); err != nil {
		t.Fatal(err)
	}
	if rec := e.do(call{method: "PUT", path: "/api/v1/me/prefs", body: `{"tour_seen":true}`, cookie: cookie, csrf: csrf}); rec.Code < 500 {
		t.Errorf("a stored record that does not read: %d", rec.Code)
	}
	if rec, _ := e.st.User(context.Background(), "alice"); rec.Prefs != "{not json" {
		t.Errorf("the record was written over: %q", rec.Prefs)
	}
	if err := e.st.SetUserPrefs(context.Background(), "alice", `{"lang":"en","theme":"dark"}`); err != nil {
		t.Fatal(err)
	}
	// The login answer carries them too.
	rec = e.do(call{method: "POST", path: "/api/v1/login", body: `{"name":"alice","password":"` + testPassword + `"}`})
	var info SessionInfo
	json.Unmarshal(rec.Body.Bytes(), &info)
	if info.Prefs == nil || info.Prefs.Theme != "dark" {
		t.Errorf("prefs at login: %+v", info)
	}
}

func TestLoginThrottling(t *testing.T) {
	e := localEnv(t)
	e.addLocal("alice", auth.RoleOperator)
	for i := 0; i < 5; i++ {
		if _, _, code := e.login("alice", "wrong-password!"); code != 401 {
			t.Fatalf("attempt %d: %d", i+1, code)
		}
	}
	if rec := e.do(call{method: "POST", path: "/api/v1/login", body: `{"name":"alice","password":"` + testPassword + `"}`}); rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), "throttled") {
		t.Errorf("6th attempt: %d %s", rec.Code, rec.Body.String())
	}
	// Another address is not locked out.
	rec := e.do(call{method: "POST", path: "/api/v1/login", body: `{"name":"alice","password":"` + testPassword + `"}`, addr: "10.1.1.1"})
	if rec.Code != 200 {
		t.Fatalf("other address: %d", rec.Code)
	}
	var cookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		cookie = c
	}
	var info SessionInfo
	json.Unmarshal(rec.Body.Bytes(), &info)
	// The current password of a password change is under the same throttling.
	change := call{method: "PUT", path: "/api/v1/me/password", body: `{"old":"wrong-password!","new":"another-long-pw"}`, cookie: cookie, csrf: info.CSRF, addr: "10.1.1.1"}
	for i := 0; i < 5; i++ {
		if rec := e.do(change); rec.Code != http.StatusForbidden {
			t.Fatalf("wrong current password, attempt %d: %d", i+1, rec.Code)
		}
	}
	change.body = `{"old":"` + testPassword + `","new":"another-long-pw"}`
	if rec := e.do(change); rec.Code != http.StatusTooManyRequests {
		t.Errorf("6th password change: %d %s", rec.Code, rec.Body.String())
	}
	// After the delay, the login works again.
	e.clk.Advance(15 * time.Minute)
	if _, _, code := e.login("alice", testPassword); code != 200 {
		t.Errorf("after the delay: %d", code)
	}
}

// State-changing requests that a page of another site can make a browser
// send are refused in every mode, mode none (the default) included.
func TestCrossSiteRequests(t *testing.T) {
	e := newEnv(t, authConfig(auth.ModeNone), Options{})
	ct := "application/json"
	prefs := `{"lang":"fr","theme":"dark"}`
	for name, c := range map[string]call{
		"form text/plain":      {method: "PUT", path: "/api/v1/me/prefs", body: prefs, header: map[string]string{"Content-Type": "text/plain"}},
		"no content type":      {method: "PUT", path: "/api/v1/me/prefs", body: prefs, header: map[string]string{}},
		"urlencoded":           {method: "PUT", path: "/api/v1/me/prefs", body: prefs, header: map[string]string{"Content-Type": "application/x-www-form-urlencoded"}},
		"other origin":         {method: "PUT", path: "/api/v1/me/prefs", body: prefs, header: map[string]string{"Content-Type": ct, "Origin": "https://attacker.example"}},
		"null origin":          {method: "PUT", path: "/api/v1/me/prefs", body: prefs, header: map[string]string{"Content-Type": ct, "Origin": "null"}},
		"cross-site":           {method: "PUT", path: "/api/v1/me/prefs", body: prefs, header: map[string]string{"Content-Type": ct, "Sec-Fetch-Site": "cross-site"}},
		"same-site":            {method: "PUT", path: "/api/v1/me/prefs", body: prefs, header: map[string]string{"Content-Type": ct, "Sec-Fetch-Site": "same-site"}},
		"body-less":            {method: "POST", path: "/api/v1/logout", header: map[string]string{}},
		"body-less cross-site": {method: "POST", path: "/api/v1/logout", header: map[string]string{"X-Requested-With": RequestedWith, "Sec-Fetch-Site": "cross-site"}},
	} {
		if rec := e.do(c); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "cross_site") {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	// What the UI sends goes through (httptest requests are for example.com).
	for name, c := range map[string]call{
		"json":             {method: "PUT", path: "/api/v1/me/prefs", body: prefs, header: map[string]string{"Content-Type": ct}},
		"json with origin": {method: "PUT", path: "/api/v1/me/prefs", body: prefs, header: map[string]string{"Content-Type": "application/json; charset=utf-8", "Origin": "http://example.com", "Sec-Fetch-Site": "same-origin", "X-Requested-With": RequestedWith}},
		"body-less":        {method: "POST", path: "/api/v1/logout", header: map[string]string{"X-Requested-With": RequestedWith, "Origin": "http://EXAMPLE.com"}},
	} {
		if rec := e.do(c); rec.Code >= 300 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	// Reads are not concerned.
	if rec := e.do(call{method: "GET", path: "/api/v1/audit", header: map[string]string{"Sec-Fetch-Site": "cross-site"}}); rec.Code != 200 {
		t.Errorf("cross-site read: %d", rec.Code)
	}

	// With authentication: the login is under the same rules, and the
	// checks come on top of the CSRF token.
	e = localEnv(t)
	e.addLocal("alice", auth.RoleOperator)
	login := `{"name":"alice","password":"` + testPassword + `"}`
	for name, h := range map[string]map[string]string{
		"text/plain":   {"Content-Type": "text/plain"},
		"other origin": {"Content-Type": ct, "Origin": "https://attacker.example"},
		"cross-site":   {"Content-Type": ct, "Sec-Fetch-Site": "cross-site"},
	} {
		if rec := e.do(call{method: "POST", path: "/api/v1/login", body: login, header: h}); rec.Code != http.StatusForbidden || len(rec.Result().Cookies()) != 0 {
			t.Errorf("login, %s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	cookie, csrf, code := e.login("alice", testPassword)
	if code != 200 {
		t.Fatalf("login: %d", code)
	}
	if rec := e.do(call{method: "PUT", path: "/api/v1/me/prefs", body: prefs, cookie: cookie, csrf: csrf, header: map[string]string{"Content-Type": "text/plain"}}); rec.Code != http.StatusForbidden {
		t.Errorf("text/plain with a session: %d", rec.Code)
	}
	if rec := e.do(call{method: "PUT", path: "/api/v1/me/prefs", body: prefs, cookie: cookie, csrf: csrf}); rec.Code != 204 {
		t.Errorf("UI request with a session: %d %s", rec.Code, rec.Body.String())
	}
}

// The recording of the dictation is an audio/wav body, accepted on its one
// route only, with the same origin checks and the CSRF token as any write.
func TestCrossSiteDictationAudio(t *testing.T) {
	e := localEnv(t)
	e.addLocal("alice", auth.RoleOperator)
	ok := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }
	e.srv.Handle("POST /api/v1/assistant/transcribe", Reader, ok)
	e.srv.Handle("POST /api/v1/other-audio", Reader, ok)
	cookie, csrf, code := e.login("alice", testPassword)
	if code != 200 {
		t.Fatalf("login: %d", code)
	}
	wav := map[string]string{"Content-Type": "audio/wav"}
	const route, body = "/api/v1/assistant/transcribe", "RIFF....WAVE"
	if rec := e.do(call{method: "POST", path: route, body: body, cookie: cookie, csrf: csrf, header: wav}); rec.Code != 204 {
		t.Errorf("audio/wav with the token: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.do(call{method: "POST", path: route, body: body, cookie: cookie, header: wav}); rec.Code != http.StatusForbidden {
		t.Errorf("audio/wav without the token: %d", rec.Code)
	}
	if rec := e.do(call{method: "POST", path: "/api/v1/other-audio", body: body, cookie: cookie, csrf: csrf, header: wav}); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "cross_site") {
		t.Errorf("audio/wav on another route: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.do(call{method: "POST", path: route, body: body, cookie: cookie, csrf: csrf, header: map[string]string{"Content-Type": "text/plain"}}); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "cross_site") {
		t.Errorf("text/plain on the route: %d %s", rec.Code, rec.Body.String())
	}
	for name, h := range map[string]map[string]string{
		"other origin": {"Content-Type": "audio/wav", "Origin": "https://attacker.example"},
		"cross-site":   {"Content-Type": "audio/wav", "Sec-Fetch-Site": "cross-site"},
	} {
		if rec := e.do(call{method: "POST", path: route, body: body, cookie: cookie, csrf: csrf, header: h}); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "cross_site") {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
}

// Sessions end after 12 h without activity and 7 days after the login
// whatever the activity; a password change ends the other sessions.
func TestSessionLifetime(t *testing.T) {
	e := localEnv(t)
	e.addLocal("alice", auth.RoleOperator)
	alive := func(c *http.Cookie) bool {
		return e.do(call{method: "GET", path: "/api/v1/audit", cookie: c}).Code == 200
	}
	cookie, _, _ := e.login("alice", testPassword)
	for used := time.Duration(0); used < 7*24*time.Hour-6*time.Hour; used += 5 * time.Hour {
		if !alive(cookie) {
			t.Fatalf("active session ended after %v", used)
		}
		e.clk.Advance(5 * time.Hour)
	}
	e.clk.Advance(6 * time.Hour)
	if alive(cookie) {
		t.Error("session alive more than 7 days after the login")
	}
	idle, _, _ := e.login("alice", testPassword)
	e.clk.Advance(12*time.Hour + time.Minute)
	if alive(idle) {
		t.Error("session alive after 12 h without activity")
	}
	// Own password change: the session in use stays, the others end.
	a1, csrf1, _ := e.login("alice", testPassword)
	a2, _, _ := e.login("alice", testPassword)
	if rec := e.do(call{method: "PUT", path: "/api/v1/me/password", body: `{"old":"` + testPassword + `","new":"another-long-pw"}`, cookie: a1, csrf: csrf1}); rec.Code != 204 {
		t.Fatalf("password change: %d %s", rec.Code, rec.Body.String())
	}
	if !alive(a1) || alive(a2) {
		t.Errorf("after the password change: session in use %v, other session %v", alive(a1), alive(a2))
	}
}

// Authentication fails closed: when the sessions cannot be read (request
// given up, store closed), the request is refused, never served as in mode
// none.
func TestAuthFailsClosed(t *testing.T) {
	e := localEnv(t)
	e.addLocal("alice", auth.RoleOperator)
	cookie, csrf, _ := e.login("alice", testPassword)
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	for _, c := range []call{
		{method: "GET", path: "/api/v1/audit", ctx: gone, cookie: cookie},
		{method: "GET", path: "/api/v1/session", ctx: gone, cookie: cookie},
		{method: "PUT", path: "/api/v1/me/prefs", body: `{"lang":"fr"}`, ctx: gone, cookie: cookie, csrf: csrf},
		{method: "POST", path: "/api/v1/login", body: `{"name":"alice","password":"` + testPassword + `"}`, ctx: gone},
	} {
		if rec := e.do(c); rec.Code != http.StatusServiceUnavailable {
			t.Errorf("cancelled %s %s: %d %s", c.method, c.path, rec.Code, rec.Body.String())
		}
	}
	e.st.Close()
	for _, path := range []string{"/api/v1/audit", "/api/v1/session"} {
		if rec := e.do(call{method: "GET", path: path, cookie: cookie}); rec.Code != http.StatusServiceUnavailable {
			t.Errorf("store closed, %s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
}

func TestLDAPAuthentication(t *testing.T) {
	srv := ldaptest.Start(t)
	cfg := authConfig(auth.ModeLDAP)
	cfg.LDAP = config.LDAP{URL: srv.URL, CAFile: srv.CAFile, BindDN: ldaptest.ServiceDN, BindPassword: ldaptest.ServicePass,
		UserBaseDN: ldaptest.PeopleBase, UserFilter: "(uid=%s)", UserAttribute: "uid", GroupBaseDN: ldaptest.GroupBase,
		GroupMemberAttribute: "member", OperatorGroups: []string{ldaptest.OperatorGroupDN}, ReaderGroups: []string{ldaptest.ReaderGroupDN}}
	e := newEnv(t, cfg, Options{})
	if info := e.session(nil); info.Mode != "ldap" || info.Authenticated {
		t.Errorf("session: %+v", info)
	}
	// A reader from the directory can read, not operate; a local account
	// does not log in.
	e.addLocal("root", auth.RoleOperator)
	if _, _, code := e.login("root", testPassword); code != 401 {
		t.Errorf("local account in LDAP mode: %d", code)
	}
	cookie, csrf, code := e.login("bob", ldaptest.BobPassword)
	if code != 200 || cookie == nil {
		t.Fatalf("bob login: %d", code)
	}
	if info := e.session(cookie); info.User != "bob" || info.Role != auth.RoleReader || info.CSRF != csrf {
		t.Errorf("bob session: %+v", info)
	}
	if rec := e.do(call{method: "GET", path: "/api/v1/audit", cookie: cookie}); rec.Code != 403 {
		t.Errorf("bob on an operator route: %d", rec.Code)
	}
	if rec := e.do(call{method: "PUT", path: "/api/v1/me/prefs", body: `{"lang":"fr","theme":"auto"}`, cookie: cookie, csrf: csrf}); rec.Code != 204 {
		t.Errorf("bob prefs: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.do(call{method: "PUT", path: "/api/v1/me/password", body: `{"old":"x","new":"another-long-pw"}`, cookie: cookie, csrf: csrf}); rec.Code != 400 || !strings.Contains(rec.Body.String(), "not_local") {
		t.Errorf("password change of a directory account: %d %s", rec.Code, rec.Body.String())
	}
	if _, _, code := e.login("carol", ldaptest.CarolPassword); code != 401 {
		t.Errorf("carol (no group): %d", code)
	}
	op, _, code := e.login("alice", ldaptest.AlicePassword)
	if code != 200 {
		t.Fatalf("alice login: %d", code)
	}
	if rec := e.do(call{method: "GET", path: "/api/v1/audit", cookie: op}); rec.Code != 200 {
		t.Errorf("alice on an operator route: %d", rec.Code)
	}

	// Directory down: 503, not counted as a failed attempt.
	down := cfg
	down.LDAP.URL = "ldaps://127.0.0.1:1"
	e2 := newEnv(t, down, Options{})
	for i := 0; i < 6; i++ {
		if rec := e2.do(call{method: "POST", path: "/api/v1/login", body: `{"name":"bob","password":"` + ldaptest.BobPassword + `"}`}); rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "directory_unavailable") {
			t.Fatalf("directory down, attempt %d: %d %s", i+1, rec.Code, rec.Body.String())
		}
	}
}

// The session cookie is Secure whenever the browser is on HTTPS: the
// listener serves TLS, or the browser says so (reverse proxy).
func TestSecureCookieAndHSTS(t *testing.T) {
	login := func(e *env, origin string) *http.Cookie {
		t.Helper()
		e.addLocal("alice", auth.RoleOperator)
		h := map[string]string{"Content-Type": "application/json"}
		if origin != "" {
			h["Origin"] = origin
		}
		rec := e.do(call{method: "POST", path: "/api/v1/login", body: `{"name":"alice","password":"` + testPassword + `"}`, header: h})
		if rec.Code != 200 || len(rec.Result().Cookies()) != 1 {
			t.Fatalf("login: %d %s", rec.Code, rec.Body.String())
		}
		return rec.Result().Cookies()[0]
	}
	tls := newEnv(t, authConfig(auth.ModeLocal), Options{TLS: true})
	if !login(tls, "").Secure {
		t.Error("TLS listener: cookie without Secure")
	}
	if !login(localEnv(t), "https://example.com").Secure {
		t.Error("HTTPS origin behind a proxy: cookie without Secure")
	}
	if login(localEnv(t), "http://example.com").Secure {
		t.Error("plain HTTP: the browser would drop a Secure cookie")
	}
	if got := tls.do(call{method: "GET", path: "/healthz"}).Header().Get("Strict-Transport-Security"); got != "max-age=31536000" {
		t.Errorf("TLS: Strict-Transport-Security %q", got)
	}
	if got := localEnv(t).do(call{method: "GET", path: "/healthz"}).Header().Get("Strict-Transport-Security"); got != "" {
		t.Errorf("plain HTTP: Strict-Transport-Security %q", got)
	}
}

// Routes of other packages go through Handle with their role; the caller
// and the audit helper are at hand.
func TestHandleExtension(t *testing.T) {
	e := localEnv(t)
	e.addLocal("alice", auth.RoleOperator)
	e.addLocal("bob", auth.RoleReader)
	e.srv.Handle("GET /api/v1/clusters/{id}/topics", Reader, func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, 200, map[string]string{"cluster": r.PathValue("id"), "user": e.srv.User(r).Name})
	})
	e.srv.Handle("POST /api/v1/clusters/{id}/topics", Operator, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name string `json:"name"`
		}
		if err := DecodeJSON(r, &body); err != nil {
			e.srv.Fail(w, r, err)
			return
		}
		if body.Name == "" {
			e.srv.Fail(w, r, BadRequest("name is required"))
			return
		}
		if body.Name == "gone" {
			e.srv.Fail(w, r, store.ErrNotFound)
			return
		}
		if body.Name == "busy" {
			e.srv.Fail(w, r, Error(http.StatusConflict, "group_active", "the group is active"))
			return
		}
		e.srv.Audit(r, "topic.create", r.PathValue("id")+"/"+body.Name, map[string]int{"partitions": 3})
		w.WriteHeader(http.StatusCreated)
	})
	patterns := strings.Join(e.srv.Patterns(), "\n")
	if !strings.Contains(patterns, "POST /api/v1/clusters/{id}/topics") || !strings.Contains(patterns, "GET /api/v1/session") {
		t.Errorf("patterns: %s", patterns)
	}
	if rec := e.do(call{method: "GET", path: "/api/v1/clusters/banc/topics"}); rec.Code != 401 {
		t.Errorf("anonymous: %d", rec.Code)
	}
	bob, bcsrf, _ := e.login("bob", testPassword)
	if rec := e.do(call{method: "GET", path: "/api/v1/clusters/banc/topics", cookie: bob}); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"cluster":"banc"`) || !strings.Contains(rec.Body.String(), `"user":"bob"`) {
		t.Errorf("reader read: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.do(call{method: "POST", path: "/api/v1/clusters/banc/topics", body: `{"name":"t"}`, cookie: bob, csrf: bcsrf}); rec.Code != 403 || !strings.Contains(rec.Body.String(), "forbidden") {
		t.Errorf("reader write: %d %s", rec.Code, rec.Body.String())
	}
	alice, acsrf, _ := e.login("alice", testPassword)
	for body, want := range map[string]int{`{"name":"t"}`: 201, `{"name":""}`: 400, `{"name":"gone"}`: 404, `{"name":"busy"}`: 409, `{"nom":"t"}`: 400, `{`: 400} {
		if rec := e.do(call{method: "POST", path: "/api/v1/clusters/banc/topics", body: body, cookie: alice, csrf: acsrf}); rec.Code != want {
			t.Errorf("%s: %d %s, want %d", body, rec.Code, rec.Body.String(), want)
		}
	}
	rec := e.do(call{method: "POST", path: "/api/v1/clusters/banc/topics", body: `{"name":"busy"}`, cookie: alice, csrf: acsrf})
	if !strings.Contains(rec.Body.String(), `"code":"group_active"`) {
		t.Errorf("typed error: %s", rec.Body.String())
	}
	entries, _ := e.st.Audits(context.Background(), 1, 0)
	if len(entries) != 1 || entries[0].Actor != "alice" || entries[0].Action != "topic.create" || entries[0].Target != "banc/t" || string(entries[0].Details) != `{"partitions":3}` {
		t.Errorf("audit: %+v", entries)
	}
	// Unknown API paths answer JSON 404, wrong methods 405.
	if rec := e.do(call{method: "GET", path: "/api/v1/nothing"}); rec.Code != 404 || !strings.Contains(rec.Body.String(), "not_found") {
		t.Errorf("unknown route: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.do(call{method: "DELETE", path: "/api/v1/clusters/banc/topics", cookie: alice, csrf: acsrf}); rec.Code != 405 {
		t.Errorf("wrong method: %d", rec.Code)
	}
}

func TestUIFallback(t *testing.T) {
	without := New(Options{})
	rec := httptest.NewRecorder()
	without.ServeHTTP(rec, httptest.NewRequest("GET", "/topics/orders", nil))
	if rec.Code != 404 {
		t.Errorf("no UI: %d", rec.Code)
	}
	ui := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<html>" + r.URL.Path))
	})
	with := New(Options{UI: ui})
	for _, path := range []string{"/", "/topics/orders", "/assets/app.js"} {
		rec := httptest.NewRecorder()
		with.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 200 || rec.Body.String() != "<html>"+path {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
	for _, path := range []string{"/api/v1/nothing", "/api/"} {
		rec := httptest.NewRecorder()
		with.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 404 || !strings.Contains(rec.Body.String(), "not_found") {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
}

// The bounds of a reading take a duration back from now; the other dates do not (step 16 of the lot R0).
func TestTimeOrSpanParam(t *testing.T) {
	s := New(Options{Clock: clock.NewManual(t0)})
	req := func(q string) *http.Request { return httptest.NewRequest("GET", "/x?"+q, nil) }
	for q, back := range map[string]time.Duration{"from=-PT15M": 15 * time.Minute, "from=-P1DT2H30M5S": 26*time.Hour + 30*time.Minute + 5*time.Second, "from=-P2D": 48 * time.Hour, "from=-PT90S": 90 * time.Second} {
		if at, err := s.TimeOrSpanParam(req(q), "from"); err != nil || !at.Equal(t0.Add(-back)) {
			t.Errorf("%s: %v %v", q, at, err)
		}
	}
	if at, err := s.TimeOrSpanParam(req("from="+jsonNum(t0.UnixMilli())), "from"); err != nil || !at.Equal(t0) {
		t.Errorf("epoch ms: %v %v", at, err)
	}
	for _, q := range []string{"from=-P", "from=-PT", "from=-P1W", "from=-P1M", "from=-P1Y", "from=-PT1.5H", "from=-PT0S", "from=-P9999D", "from=-5", "from=-pt5m", "from=-P1DT", "from=-PT15M&cursor=abc"} {
		if _, err := s.TimeOrSpanParam(req(q), "from"); err == nil {
			t.Errorf("%s accepted", q)
		}
	}
	// TimeParam itself still refuses a duration: the other routes take dates only.
	if _, err := s.TimeParam(req("at=-PT15M"), "at"); err == nil {
		t.Error("TimeParam accepted a duration")
	}
}

func TestParams(t *testing.T) {
	clk := clock.NewManual(t0)
	s := New(Options{Clock: clk})
	req := func(q string) *http.Request { return httptest.NewRequest("GET", "/x?"+q, nil) }
	if at, err := s.TimeParam(req(""), "at"); err != nil || !at.Equal(t0) {
		t.Errorf("default: %v %v", at, err)
	}
	if at, err := s.TimeParam(req("at="+jsonNum(t0.Add(time.Hour).UnixMilli())), "at"); err != nil || !at.Equal(t0.Add(time.Hour)) {
		t.Errorf("epoch ms: %v %v", at, err)
	}
	if at, err := s.TimeParam(req("at=2026-10-30T14:00:00%2B02:00"), "at"); err != nil || !at.Equal(t0) || at.Location() != time.UTC {
		t.Errorf("RFC 3339: %v %v", at, err)
	}
	for _, q := range []string{"at=yesterday", "at=-1", "at=7258118400001", "at=2300-01-01T00:00:00Z"} {
		if _, err := s.TimeParam(req(q), "at"); err == nil {
			t.Errorf("%s accepted", q)
		}
	}
	if n, err := IntParam(req("n=5"), "n", 1, 1, 10); err != nil || n != 5 {
		t.Errorf("int: %d %v", n, err)
	}
	if _, err := IntParam(req("n=11"), "n", 1, 1, 10); err == nil {
		t.Error("out of range accepted")
	}
	if !BoolParam(req("b=yes"), "b", false) || BoolParam(req("b=off"), "b", true) || !BoolParam(req(""), "b", true) {
		t.Error("bool")
	}
	if l := ListParam(req("l=a,b&l=%20c%20"), "l"); strings.Join(l, "|") != "a|b|c" {
		t.Errorf("list: %v", l)
	}
	items := []int{1, 2, 3, 4, 5}
	if p, err := Paginate(req("limit=2&offset=3"), items); err != nil || p.Total != 5 || p.Offset != 3 || len(p.Items) != 2 || p.Items[0] != 4 {
		t.Errorf("page: %+v %v", p, err)
	}
	if p, err := Paginate(req("offset=9"), items); err != nil || p.Items == nil || len(p.Items) != 0 {
		t.Errorf("past the end: %+v %v", p, err)
	}
	if _, err := Paginate(req("limit=0"), items); err == nil {
		t.Error("limit 0 accepted")
	}
	b, _ := json.Marshal(Page[int]{Items: []int{}})
	if string(b) != `{"total":0,"offset":0,"items":[]}` {
		t.Errorf("page JSON: %s", b)
	}
}

// Outside a guarded route the caller is nobody, never the operator of mode
// none; mode none still gives that operator to the guarded routes.
func TestUserOutsideGuard(t *testing.T) {
	srv := New(Options{})
	if u := srv.User(httptest.NewRequest("GET", "/", nil)); u.Name != "" || u.Role != "" || u.NoAuth {
		t.Errorf("unguarded caller: %+v", u)
	}
	e := newEnv(t, authConfig(auth.ModeNone), Options{})
	e.srv.Handle("GET /api/v1/whoami", Reader, func(w http.ResponseWriter, r *http.Request) {
		u := e.srv.User(r)
		WriteJSON(w, 200, map[string]any{"user": u.Name, "role": u.Role, "noauth": u.NoAuth})
	})
	if rec := e.do(call{method: "GET", path: "/api/v1/whoami"}); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"role":"operator"`) || !strings.Contains(rec.Body.String(), `"noauth":true`) {
		t.Errorf("mode none: %d %s", rec.Code, rec.Body.String())
	}
}
