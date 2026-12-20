package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/auth/oidctest"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

const oidcCallback = "https://koncierge.example/api/v1/login/oidc/callback"

// oidcEnv is a server in oidc mode in front of the fake provider, both on the clock of the server.
func oidcEnv(t *testing.T, groups ...string) (*env, *oidctest.Server) {
	t.Helper()
	srv := oidctest.Start(t)
	cfg := authConfig(auth.ModeOIDC)
	cfg.OIDC = config.OIDC{Issuer: srv.URL, ClientID: srv.ClientID, ClientSecret: srv.ClientSecret, RedirectURL: oidcCallback,
		UsernameClaim: "preferred_username", GroupsClaim: "groups", OperatorGroups: []string{"ops"}, ReaderGroups: []string{"read"}}
	e := newEnv(t, cfg, Options{})
	e.clk.Set(oidctest.Epoch)
	srv.Update(func(s *oidctest.Settings) { s.Now = e.clk.Now; s.Groups = groups })
	return e, srv
}

// start walks the first leg: the redirect to the provider, then the browser's trip there, which gives the callback address.
func (e *env) oidcStart(t *testing.T, srv *oidctest.Server) (callback string, flow *http.Cookie) {
	t.Helper()
	rec := e.do(call{method: "GET", path: "/api/v1/login/oidc"})
	loc := rec.Header().Get("Location")
	if rec.Code != http.StatusFound || !strings.HasPrefix(loc, srv.URL+"/authorize?") {
		t.Fatalf("start: %d %q", rec.Code, loc)
	}
	for _, c := range rec.Result().Cookies() {
		flow = c
	}
	if flow == nil || !flow.HttpOnly || !flow.Secure {
		t.Fatalf("flow cookie: %+v", flow)
	}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Get(loc)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	back, err := resp.Location()
	if err != nil {
		t.Fatal(err)
	}
	return "/api/v1/login/oidc/callback?" + back.RawQuery, flow
}

func TestOIDCRoutesSignIn(t *testing.T) {
	e, srv := oidcEnv(t, "ops")
	cb, flow := e.oidcStart(t, srv)
	rec := e.do(call{method: "GET", path: cb, cookie: flow})
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/" {
		t.Fatalf("callback: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	var session *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.CookieName {
			session = c
		}
	}
	if session == nil || !session.Secure || !session.HttpOnly {
		t.Fatalf("session cookie: %+v", session)
	}
	if info := e.session(session); info.Mode != "oidc" || !info.Authenticated || info.User != "alice" || info.Role != auth.RoleOperator {
		t.Errorf("session: %+v", info)
	}
	// Used once.
	rec = e.do(call{method: "GET", path: cb, cookie: flow})
	if rec.Header().Get("Location") != "/login?error=flow" {
		t.Errorf("replay: %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestOIDCRoutesRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		groups []string
		edit   func(url.Values)
		want   string
	}{
		"the provider says no": {[]string{"ops"}, func(q url.Values) {
			q.Del("code")
			q.Set("error", "access_denied")
			q.Set("error_description", "secret detail")
		}, "cancelled"},
		"forged state": {[]string{"ops"}, func(q url.Values) { q.Set("state", "forged") }, "state"},
		"no role":      {[]string{"staff"}, func(url.Values) {}, "denied"},
		"code missing": {[]string{"ops"}, func(q url.Values) { q.Del("code") }, "provider"},
	} {
		t.Run(name, func(t *testing.T) {
			e, srv := oidcEnv(t, tc.groups...)
			cb, flow := e.oidcStart(t, srv)
			u, _ := url.Parse(cb)
			q := u.Query()
			tc.edit(q)
			rec := e.do(call{method: "GET", path: u.Path + "?" + q.Encode(), cookie: flow})
			loc := rec.Header().Get("Location")
			if rec.Code != http.StatusFound || loc != "/login?error="+tc.want || strings.Contains(loc, "secret") {
				t.Errorf("%d %q, want error=%s", rec.Code, loc, tc.want)
			}
			for _, c := range rec.Result().Cookies() {
				if c.Name == auth.CookieName && c.Value != "" {
					t.Errorf("a session was opened")
				}
			}
			// Written once to the audit trail, by Finish: the route adds nothing (but for the forged state, below).
			rows, err := e.st.Audits(t.Context(), 50, 0)
			n := 0
			for _, r := range rows {
				if r.Action == "login.failure" {
					n++
				}
			}
			// A return that names nobody (forged state, error of the provider, code missing) is made at will from a sign-in just
			// started: it goes to the application log, not to the trail. A person refused is in the trail.
			wantAudit := 0
			if name == "no role" {
				wantAudit = 1
			}
			if err != nil || n != wantAudit {
				t.Errorf("login.failure written %d times (%v)", n, err)
			}
		})
	}
}

func TestOIDCRoutesOtherModes(t *testing.T) {
	e := localEnv(t)
	for _, p := range []string{"/api/v1/login/oidc", "/api/v1/login/oidc/callback"} {
		if rec := httptest.NewRecorder(); true {
			rec = e.do(call{method: "GET", path: p})
			if rec.Code != http.StatusNotFound {
				t.Errorf("%s: %d", p, rec.Code)
			}
		}
	}
}

// An account of the identity provider has no password to confirm: a 403 that says so, not a 500.
func TestOIDCAccountCannotConfirmAPassword(t *testing.T) {
	e, _ := oidcEnv(t, "ops")
	if err := e.st.SaveUser(t.Context(), store.User{Name: "alice", Role: string(auth.RoleOperator), Source: auth.SourceOIDC, Subject: "s sub"}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/", nil).WithContext(context.WithValue(t.Context(), userKey{}, auth.User{Name: "alice"}))
	req.RemoteAddr = "10.0.0.9:1234"
	rec := httptest.NewRecorder()
	if e.srv.confirmCurrent(rec, req, "a-password") {
		t.Fatal("confirmed")
	}
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), codeNoPassword) {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestOIDCRoutesAccountRefusedAndAnotherAccount(t *testing.T) {
	e, srv := oidcEnv(t, "ops")
	srv.Update(func(s *oidctest.Settings) { s.Name = "System" })
	cb, flow := e.oidcStart(t, srv)
	rec := e.do(call{method: "GET", path: cb, cookie: flow})
	if loc := rec.Header().Get("Location"); loc != "/login?error=account" {
		t.Errorf("reserved name: %q", loc)
	}
	if srv.LastPrompt() != "" {
		t.Errorf("prompt %q without other=1", srv.LastPrompt())
	}
	for other, want := range map[string]string{"1": "select_account", "0": "", "true": "", "": ""} {
		path := "/api/v1/login/oidc?other=" + other
		rec := e.do(call{method: "GET", path: path})
		loc := rec.Header().Get("Location")
		if !strings.HasPrefix(loc, srv.URL+"/authorize?") {
			t.Fatalf("other=%q: %d %q", other, rec.Code, loc)
		}
		if got, _ := url.Parse(loc); got.Query().Get("prompt") != want {
			t.Errorf("other=%q: prompt %q, want %q", other, got.Query().Get("prompt"), want)
		}
	}
}
