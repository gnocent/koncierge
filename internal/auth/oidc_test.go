package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"koncierge/internal/auth/oidctest"
	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

const oidcRedirect = "http://127.0.0.1:8090/api/v1/login/oidc/callback"

// oidcRig is a service in oidc mode in front of the fake provider; the clock of both is the same manual one.
type oidcRig struct {
	t   *testing.T
	srv *oidctest.Server
	svc *Service
	st  *store.Store
	clk *clock.Manual
}

func oidcAuth(srv *oidctest.Server) config.Auth {
	cfg := authConfig(ModeOIDC)
	cfg.OIDC = config.OIDC{Issuer: srv.URL, ClientID: srv.ClientID, ClientSecret: srv.ClientSecret, RedirectURL: oidcRedirect,
		UsernameClaim: "preferred_username", GroupsClaim: "groups", OperatorGroups: []string{"koncierge-ops"}, ReaderGroups: []string{"koncierge-read"}}
	return cfg
}

func newOIDCRig(t *testing.T, groups ...string) *oidcRig {
	t.Helper()
	srv := oidctest.Start(t)
	svc, st, clk := newTestService(t, oidcAuth(srv))
	clk.Set(oidctest.Epoch)
	srv.Update(func(s *oidctest.Settings) { s.Now = clk.Now; s.Groups = groups })
	return &oidcRig{t: t, srv: srv, svc: svc, st: st, clk: clk}
}

// code walks the browser's part: the authorization endpoint, which answers with the code in a redirect.
func (r *oidcRig) code(verifier, nonce, state string) string {
	r.t.Helper()
	q := url.Values{"response_type": {"code"}, "client_id": {r.srv.ClientID}, "redirect_uri": {oidcRedirect}, "state": {state},
		"nonce": {nonce}, "code_challenge": {oidctest.PKCEChallenge(verifier)}, "code_challenge_method": {"S256"}}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Get(r.srv.URL + "/authorize?" + q.Encode())
	if err != nil {
		r.t.Fatal(err)
	}
	resp.Body.Close()
	loc, err := resp.Location()
	if err != nil {
		r.t.Fatal(err)
	}
	return loc.Query().Get("code")
}

// exchange gets a token for a fresh code and reads it, as Finish does; nonceSent is the one the authorization request carried.
func (r *oidcRig) exchange(nonceSent, nonceExpected string) (oidcResult, error) {
	r.t.Helper()
	verifier := oauth2.GenerateVerifier()
	return r.svc.oidcExchange(context.Background(), r.code(verifier, nonceSent, "s"), verifier, nonceExpected)
}

func TestOIDCRoles(t *testing.T) {
	cluster := []config.Cluster{{ID: "prod", Access: &config.Access{OperatorGroups: []string{"prod-ops"}, ReaderGroups: []string{"prod-read"}}}}
	for _, tc := range []struct {
		name     string
		groups   []string
		role     Role
		clusters map[string]Role
		allowed  bool
	}{
		{"operator", []string{"koncierge-ops", "other"}, RoleOperator, map[string]Role{"prod": RoleNone}, true},
		{"operator wins over reader", []string{"koncierge-read", "koncierge-ops"}, RoleOperator, map[string]Role{"prod": RoleNone}, true},
		{"reader", []string{"koncierge-read"}, RoleReader, map[string]Role{"prod": RoleNone}, true},
		{"no group", nil, RoleNone, map[string]Role{"prod": RoleNone}, false},
		{"unrelated groups", []string{"staff"}, RoleNone, map[string]Role{"prod": RoleNone}, false},
		{"the case matters", []string{"KONCIERGE-OPS", "Koncierge-Read"}, RoleNone, map[string]Role{"prod": RoleNone}, false},
		{"cluster only", []string{"prod-read"}, RoleNone, map[string]Role{"prod": RoleReader}, true},
		{"global and cluster", []string{"koncierge-read", "prod-ops"}, RoleReader, map[string]Role{"prod": RoleOperator}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newOIDCRig(t, tc.groups...)
			r.svc.SetClusters(cluster)
			res, err := r.exchange("n", "n")
			if err != nil {
				t.Fatal(err)
			}
			if res.Name != "alice" || res.Subject != "sub-alice" || res.Issuer != r.srv.URL {
				t.Errorf("identity: %+v", res)
			}
			if res.Role != tc.role || !roleMapsEqual(res.Clusters, tc.clusters) || res.allowed() != tc.allowed {
				t.Errorf("got role %q clusters %v allowed %v", res.Role, res.Clusters, res.allowed())
			}
		})
	}
}

func roleMapsEqual(a, b map[string]Role) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func TestOIDCClaims(t *testing.T) {
	r := newOIDCRig(t)
	// A single string is a list of one; another claim name is read as configured.
	r.svc.cfg.OIDC.GroupsClaim, r.svc.cfg.OIDC.UsernameClaim = "roles", "email"
	r.srv.Update(func(s *oidctest.Settings) {
		s.GroupsClaim, s.NameClaim = "roles", "email"
		s.Name = "alice@example.org"
		s.EmailVerified = true
	})
	// The fake provider writes the groups as a list: a lone string is checked on the reader below.
	res, err := r.exchange("n", "n")
	if err != nil || res.Name != "alice@example.org" {
		t.Fatalf("%+v %v", res, err)
	}
	for _, tc := range []struct {
		raw  string
		want []string
		bad  bool
	}{
		{`"ops"`, []string{"ops"}, false},
		{`["a","b"]`, []string{"a", "b"}, false},
		{``, nil, false},
		{`null`, nil, false},
		{`[1]`, nil, true},
		{`{"a":1}`, nil, true},
	} {
		got, err := oidcGroups([]byte(tc.raw))
		if (err != nil) != tc.bad || !slices.Equal(got, tc.want) {
			t.Errorf("%q: %v %v", tc.raw, got, err)
		}
	}
	// A token without the name claim is refused.
	r.svc.cfg.OIDC.UsernameClaim = "nickname"
	if _, err := r.exchange("n", "n"); !errors.Is(err, ErrOIDCToken) {
		t.Errorf("no name claim: %v", err)
	}
}

func TestOIDCTokenRefusals(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*oidctest.Settings)
	}{
		{"expired", func(s *oidctest.Settings) { s.Lifetime = -time.Hour }},
		{"wrong audience", func(s *oidctest.Settings) { s.Audience = "another-client" }},
		{"foreign signature", func(s *oidctest.Settings) { s.SigningKey = oidctest.NewKey(t) }},
		{"wrong issuer", func(s *oidctest.Settings) { s.Issuer = "https://elsewhere.example" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newOIDCRig(t, "koncierge-ops")
			// The discovery is done with the right issuer, the token then lies.
			if _, err := r.svc.oidcProvider(context.Background()); err != nil {
				t.Fatal(err)
			}
			r.srv.Update(tc.change)
			if _, err := r.exchange("n", "n"); !errors.Is(err, ErrOIDCToken) {
				t.Errorf("got %v", err)
			}
		})
	}
	t.Run("wrong nonce", func(t *testing.T) {
		r := newOIDCRig(t, "koncierge-ops")
		if _, err := r.exchange("sent", "expected"); !errors.Is(err, ErrOIDCToken) {
			t.Errorf("got %v", err)
		}
	})
	t.Run("a token without nonce", func(t *testing.T) {
		r := newOIDCRig(t, "koncierge-ops")
		if _, err := r.exchange("", ""); !errors.Is(err, ErrOIDCToken) {
			t.Errorf("got %v", err)
		}
	})
	t.Run("the clock of the service decides", func(t *testing.T) {
		r := newOIDCRig(t, "koncierge-ops")
		// Valid for 10 minutes by the provider's clock; the service's clock is then an hour on.
		verifier := oauth2.GenerateVerifier()
		code := r.code(verifier, "n", "s")
		r.clk.Advance(time.Hour)
		if _, err := r.svc.oidcExchange(context.Background(), code, verifier, "n"); err != nil {
			t.Fatalf("the provider's clock moved too, the token is valid by it: %v", err)
		}
		r.srv.Update(func(s *oidctest.Settings) { s.Now = func() time.Time { return oidctest.Epoch } })
		if _, err := r.exchange("n", "n"); !errors.Is(err, ErrOIDCToken) {
			t.Errorf("a token dated an hour ago was accepted: %v", err)
		}
	})
}

func TestOIDCDiscoveryIsLazyAndRetried(t *testing.T) {
	r := newOIDCRig(t, "koncierge-ops")
	// Nothing was asked at the start; a failed discovery is not kept.
	r.srv.Update(func(s *oidctest.Settings) { s.Issuer = "https://elsewhere.example" })
	if _, err := r.svc.oidcProvider(context.Background()); !errors.Is(err, ErrOIDCProvider) {
		t.Fatalf("got %v", err)
	}
	r.srv.Update(func(s *oidctest.Settings) { s.Issuer = "" })
	// The failure is kept for a while, whatever the provider does now.
	if _, err := r.svc.oidcProvider(context.Background()); !errors.Is(err, ErrOIDCProvider) {
		t.Fatalf("failure not kept: %v", err)
	}
	r.clk.Advance(oidcFailKept + time.Second)
	if _, err := r.exchange("n", "n"); err != nil {
		t.Errorf("after the provider recovered: %v", err)
	}
}

// begin starts a sign-in and returns the address of the provider and the flow cookie.
func (r *oidcRig) begin() (string, *http.Cookie) {
	r.t.Helper()
	rec := httptest.NewRecorder()
	to, err := r.svc.Begin(rec, httptest.NewRequest("GET", "/api/v1/login/oidc", nil))
	if err != nil {
		r.t.Fatal(err)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == oidcFlowCookie {
			return to, c
		}
	}
	r.t.Fatal("no flow cookie")
	return "", nil
}

// browse follows the provider's redirect to the callback address.
func (r *oidcRig) browse(authURL string) *url.URL {
	r.t.Helper()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Get(authURL)
	if err != nil {
		r.t.Fatal(err)
	}
	resp.Body.Close()
	loc, err := resp.Location()
	if err != nil {
		r.t.Fatal(err)
	}
	return loc
}

func (r *oidcRig) finish(cb *url.URL, flow *http.Cookie) (User, *httptest.ResponseRecorder, error) {
	req := httptest.NewRequest("GET", cb.RequestURI(), nil)
	req.RemoteAddr = "10.0.0.1:1234"
	if flow != nil {
		req.AddCookie(flow)
	}
	rec := httptest.NewRecorder()
	u, err := r.svc.Finish(context.Background(), rec, req)
	return u, rec, err
}

// signIn is the whole walk.
func (r *oidcRig) signIn() (User, *httptest.ResponseRecorder, error) {
	to, flow := r.begin()
	return r.finish(r.browse(to), flow)
}

func TestOIDCSignIn(t *testing.T) {
	ctx := context.Background()
	r := newOIDCRig(t, "koncierge-ops", "prod-read")
	r.svc.SetClusters([]config.Cluster{{ID: "prod", Access: &config.Access{ReaderGroups: []string{"prod-read"}}}})
	to, flow := r.begin()
	if !flow.HttpOnly || flow.SameSite != http.SameSiteLaxMode || flow.MaxAge != 600 || flow.Secure {
		t.Errorf("flow cookie: %+v", flow)
	}
	au, _ := url.Parse(to)
	if q := au.Query(); q.Get("code_challenge_method") != "S256" || q.Get("nonce") == "" || q.Get("state") == "" ||
		strings.Contains(flow.Value, q.Get("state")) || strings.Contains(flow.Value, q.Get("nonce")) {
		t.Errorf("authorization address: %v, cookie %q", au.Query(), flow.Value)
	}
	u, rec, err := r.finish(r.browse(to), flow)
	if err != nil || u.Name != "alice" || u.Role != RoleOperator || u.RoleOn("prod") != RoleReader {
		t.Fatalf("%+v %v", u, err)
	}
	if got, err := r.svc.Resolve(ctx, withSession(rec, "GET", "/")); err != nil || got.Name != "alice" || got.Role != RoleOperator {
		t.Errorf("resolve: %+v %v", got, err)
	}
	stored, _ := r.st.User(ctx, "alice")
	if stored.Source != SourceOIDC || stored.Password != "" || stored.Subject != r.srv.URL+" sub-alice" || stored.LastLoginMs == 0 {
		t.Errorf("recorded account: %+v", stored)
	}
	var cleared, session bool
	for _, c := range rec.Result().Cookies() {
		cleared = cleared || (c.Name == oidcFlowCookie && c.MaxAge < 0)
		session = session || (c.Name == CookieName && c.Value != "" && !c.Secure)
	}
	if !cleared || !session {
		t.Errorf("cookies: cleared %v, session %v", cleared, session)
	}
	// The password door stays shut in this mode.
	if _, err := r.svc.Login(ctx, httptest.NewRecorder(), loginFrom("10.0.0.1"), "alice", "whatever-password"); !errors.Is(err, ErrInvalid) {
		t.Errorf("password login: %v", err)
	}
	// A second sign-in of the same person works and keeps the account.
	if _, _, err := r.signIn(); err != nil {
		t.Errorf("second sign-in: %v", err)
	}
}

func TestOIDCSecureByRedirectScheme(t *testing.T) {
	r := newOIDCRig(t, "koncierge-ops")
	r.svc.cfg.OIDC.RedirectURL = "https://koncierge.example/api/v1/login/oidc/callback"
	to, flow := r.begin()
	if !flow.Secure {
		t.Error("the flow cookie is not Secure")
	}
	r.srv.Update(func(s *oidctest.Settings) { s.Now = r.clk.Now })
	// The provider only redirects where the request said: the https address is not served, the redirect is read, not followed.
	_, rec, err := r.finish(r.browse(to), flow)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range rec.Result().Cookies() {
		if !c.Secure {
			t.Errorf("%s is not Secure", c.Name)
		}
	}
}

func TestOIDCRefusals(t *testing.T) {
	ctx := context.Background()
	t.Run("wrong state", func(t *testing.T) {
		r := newOIDCRig(t, "koncierge-ops")
		to, flow := r.begin()
		cb := r.browse(to)
		q := cb.Query()
		q.Set("state", "forged")
		cb.RawQuery = q.Encode()
		if _, _, err := r.finish(cb, flow); !errors.Is(err, ErrOIDCState) {
			t.Errorf("got %v", err)
		}
		// The flow is gone: the right state does not work afterwards.
		if _, _, err := r.finish(r.browse(to), flow); !errors.Is(err, ErrOIDCFlow) {
			t.Errorf("flow kept after a refusal: %v", err)
		}
	})
	t.Run("expired flow", func(t *testing.T) {
		r := newOIDCRig(t, "koncierge-ops")
		to, flow := r.begin()
		cb := r.browse(to)
		r.clk.Advance(oidcFlowTTL + time.Second)
		if _, _, err := r.finish(cb, flow); !errors.Is(err, ErrOIDCFlow) {
			t.Errorf("got %v", err)
		}
	})
	t.Run("replayed flow", func(t *testing.T) {
		r := newOIDCRig(t, "koncierge-ops")
		to, flow := r.begin()
		cb := r.browse(to)
		if _, _, err := r.finish(cb, flow); err != nil {
			t.Fatal(err)
		}
		if _, _, err := r.finish(cb, flow); !errors.Is(err, ErrOIDCFlow) {
			t.Errorf("got %v", err)
		}
		if _, _, err := r.finish(cb, nil); !errors.Is(err, ErrOIDCFlow) {
			t.Errorf("without cookie: %v", err)
		}
	})
	t.Run("the provider says no", func(t *testing.T) {
		r := newOIDCRig(t, "koncierge-ops")
		to, flow := r.begin()
		au, _ := url.Parse(to)
		cb, _ := url.Parse("/api/v1/login/oidc/callback?error=access_denied&error_description=secret+detail&state=" + au.Query().Get("state"))
		if _, _, err := r.finish(cb, flow); !errors.Is(err, ErrOIDCProvider) {
			t.Errorf("got %v", err)
		}
	})
	t.Run("another subject under the same name", func(t *testing.T) {
		r := newOIDCRig(t, "koncierge-ops")
		if _, _, err := r.signIn(); err != nil {
			t.Fatal(err)
		}
		r.srv.Update(func(s *oidctest.Settings) { s.Subject = "sub-mallory" })
		if _, _, err := r.signIn(); !errors.Is(err, ErrOIDCDenied) {
			t.Errorf("got %v", err)
		}
		if stored, _ := r.st.User(ctx, "alice"); stored.Subject != r.srv.URL+" sub-alice" {
			t.Errorf("the binding moved: %q", stored.Subject)
		}
	})
	t.Run("reserved name", func(t *testing.T) {
		r := newOIDCRig(t, "koncierge-ops")
		r.srv.Update(func(s *oidctest.Settings) { s.Name = "System" })
		if _, _, err := r.signIn(); !errors.Is(err, ErrOIDCDenied) {
			t.Errorf("got %v", err)
		}
		if _, err := r.st.User(ctx, "system"); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("an account was made: %v", err)
		}
	})
	t.Run("account of another source", func(t *testing.T) {
		r := newOIDCRig(t, "koncierge-ops")
		if err := r.st.CreateUser(ctx, store.User{Name: "Alice", Role: "operator", Source: SourceLocal, Password: "x"}); err != nil {
			t.Fatal(err)
		}
		if _, _, err := r.signIn(); !errors.Is(err, ErrOIDCDenied) {
			t.Errorf("got %v", err)
		}
		if stored, _ := r.st.User(ctx, "Alice"); stored.Source != SourceLocal {
			t.Errorf("the local account was taken: %+v", stored)
		}
	})
	t.Run("no role", func(t *testing.T) {
		r := newOIDCRig(t, "staff")
		if _, _, err := r.signIn(); !errors.Is(err, ErrOIDCDenied) {
			t.Errorf("got %v", err)
		}
		if _, err := r.st.User(ctx, "alice"); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("an account was made: %v", err)
		}
	})
}

func TestOIDCFlowsAreBounded(t *testing.T) {
	f := oidcFlowStore{max: 50}
	now := oidctest.Epoch
	for i := range f.max + 5 {
		f.add(fmt.Sprint("f", i), oidcFlow{expires: now.Add(time.Hour)}, now)
	}
	if len(f.flows) != f.max {
		t.Errorf("%d flows kept", len(f.flows))
	}
	if _, ok := f.take("f0", now); ok {
		t.Error("the oldest flow is still there")
	}
	if _, ok := f.take(fmt.Sprint("f", f.max+4), now); !ok {
		t.Error("the newest flow is gone")
	}
	if (&oidcFlowStore{}).limit() != 20000 {
		t.Error("default bound")
	}
}

func (r *oidcRig) loginFailures() int {
	r.t.Helper()
	rows, err := r.st.Audits(context.Background(), 100, 0)
	if err != nil {
		r.t.Fatal(err)
	}
	n := 0
	for _, e := range rows {
		if e.Action == "login.failure" {
			n++
		}
	}
	return n
}

func TestOIDCCallbackNoiseIsNotAudited(t *testing.T) {
	r := newOIDCRig(t, "koncierge-ops")
	cb, _ := url.Parse("/api/v1/login/oidc/callback?state=x&code=y")
	if _, _, err := r.finish(cb, nil); !errors.Is(err, ErrOIDCFlow) {
		t.Fatalf("no cookie: %v", err)
	}
	if _, _, err := r.finish(cb, &http.Cookie{Name: oidcFlowCookie, Value: "unknown"}); !errors.Is(err, ErrOIDCFlow) {
		t.Fatalf("unknown flow: %v", err)
	}
	if n := r.loginFailures(); n != 0 {
		t.Errorf("%d login.failure lines for noise", n)
	}
	// A wrong state is noise too: it names nobody, and a loop of them must not grow the trail.
	for range 5 {
		to, flow := r.begin()
		cb = r.browse(to)
		q := cb.Query()
		q.Set("state", "forged")
		cb.RawQuery = q.Encode()
		if _, _, err := r.finish(cb, flow); !errors.Is(err, ErrOIDCState) {
			t.Fatal(err)
		}
	}
	if n := r.loginFailures(); n != 0 {
		t.Errorf("%d login.failure lines for a bad state", n)
	}
	// A refusal that concerns a person who was identified is audited, once.
	r.srv.Update(func(s *oidctest.Settings) { s.Groups = []string{"staff"} })
	if _, _, err := r.signIn(); !errors.Is(err, ErrOIDCDenied) {
		t.Fatal(err)
	}
	if n := r.loginFailures(); n != 1 {
		t.Errorf("%d login.failure lines for a refused account", n)
	}
}

func TestOIDCRescueNameIsReserved(t *testing.T) {
	ctx := context.Background()
	for _, name := range []string{"admin", "Admin"} {
		r := newOIDCRig(t, "koncierge-ops")
		r.srv.Update(func(s *oidctest.Settings) { s.Name = name })
		if _, _, err := r.signIn(); !errors.Is(err, ErrOIDCAccount) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := r.st.User(ctx, "admin"); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s: an account was made: %v", name, err)
		}
		// The trail does not carry the reserved name as the actor, and keeps the name tried.
		rows, _ := r.st.Audits(ctx, 100, 0)
		for _, e := range rows {
			if e.Action == "login.failure" && strings.EqualFold(e.Actor, name) {
				t.Errorf("%s: the audit line is written in the name of the account", name)
			}
		}
		if err := r.svc.Bootstrap(ctx, rescuePassword); err != nil || !r.svc.RescueOpen() {
			t.Errorf("%s: the rescue does not open: %v", name, err)
		}
	}
}

func TestOIDCEmailNameNeedsAVerifiedEmail(t *testing.T) {
	for name, tc := range map[string]struct {
		claim any
		ok    bool
	}{"true": {true, true}, "absent": {nil, false}, "false": {false, false}, "string": {"true", false}} {
		t.Run(name, func(t *testing.T) {
			r := newOIDCRig(t, "koncierge-ops")
			r.svc.cfg.OIDC.UsernameClaim = "email"
			r.srv.Update(func(s *oidctest.Settings) {
				s.NameClaim, s.Name, s.EmailVerified = "email", "alice@example.org", tc.claim
			})
			_, err := r.exchange("n", "n")
			if tc.ok != (err == nil) || (!tc.ok && !errors.Is(err, ErrOIDCAccount)) {
				t.Errorf("got %v", err)
			}
		})
	}
	// Another name claim is not concerned.
	r := newOIDCRig(t, "koncierge-ops")
	if _, err := r.exchange("n", "n"); err != nil {
		t.Errorf("preferred_username without email_verified: %v", err)
	}
}

func TestOIDCRemovedFromAllGroupsLosesSessionsAndTokens(t *testing.T) {
	ctx := context.Background()
	r := newOIDCRig(t, "koncierge-ops")
	_, rec, err := r.signIn()
	if err != nil {
		t.Fatal(err)
	}
	h := SessionHash(withSession(rec, "GET", "/"))
	if _, err := r.st.CreateToken(ctx, store.Token{Hash: "tok", User: "alice", Name: "mine", CreatedMs: 1}); err != nil {
		t.Fatal(err)
	}
	r.srv.Update(func(s *oidctest.Settings) { s.Groups = []string{"staff"} })
	if _, _, err := r.signIn(); !errors.Is(err, ErrOIDCDenied) {
		t.Fatalf("got %v", err)
	}
	if _, err := r.st.SessionByHash(ctx, h); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the old session survived: %v", err)
	}
	if toks, _ := r.st.Tokens(ctx, "alice"); len(toks) != 0 {
		t.Errorf("%d personal tokens survived", len(toks))
	}
	// A stranger with no role changes nothing and makes no account.
	r.srv.Update(func(s *oidctest.Settings) { s.Name, s.Subject = "bob", "sub-bob" })
	if _, _, err := r.signIn(); !errors.Is(err, ErrOIDCDenied) {
		t.Fatalf("got %v", err)
	}
	if _, err := r.st.User(ctx, "bob"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("an account was made: %v", err)
	}
}

func TestOIDCRefusesUnsafeNames(t *testing.T) {
	ctx := context.Background()
	for name, claim := range map[string]string{
		"kelvin sign": "\u212aevin", "long s": "\u017fam", "space": "al ice", "empty": "", "too long": strings.Repeat("a", 129),
		"slash": "al/ice", "accent": "\u00e9lise",
	} {
		t.Run(name, func(t *testing.T) {
			r := newOIDCRig(t, "koncierge-ops")
			r.srv.Update(func(s *oidctest.Settings) { s.Name = claim })
			if _, _, err := r.signIn(); err == nil || (!errors.Is(err, ErrOIDCDenied) && !errors.Is(err, ErrOIDCToken)) {
				t.Errorf("got %v", err)
			}
			if us, _ := r.st.Users(ctx); len(us) != 0 {
				t.Errorf("an account was made: %+v", us)
			}
		})
	}
	// The allowed signs pass, and the case is folded.
	r := newOIDCRig(t, "koncierge-ops")
	r.srv.Update(func(s *oidctest.Settings) { s.Name = "Al.Ice_x-1@corp+tag" })
	if u, _, err := r.signIn(); err != nil || u.Name != "al.ice_x-1@corp+tag" {
		t.Errorf("%+v %v", u, err)
	}
}

func TestOIDCNameBoundOnce(t *testing.T) {
	ctx := context.Background()
	r := newOIDCRig(t, "koncierge-ops")
	save := func(name, subject, role string) error {
		return r.st.SaveUser(ctx, store.User{Name: name, Role: role, Source: SourceOIDC, Subject: subject})
	}
	// Both orders of two first sign-ins under one name: the first subject keeps it, the second is refused and changes nothing.
	for i, order := range [][2]string{{"iss sub-1", "iss sub-2"}, {"iss sub-4", "iss sub-3"}} {
		name := fmt.Sprint("person", i)
		if err := save(name, order[0], "reader"); err != nil {
			t.Fatal(err)
		}
		if err := save(name, order[1], "operator"); !errors.Is(err, store.ErrSubjectBound) {
			t.Fatalf("%v: got %v", order, err)
		}
		if u, _ := r.st.User(ctx, name); u.Subject != order[0] || u.Role != "reader" {
			t.Errorf("%v: the account moved: %+v", order, u)
		}
		if err := save(name, order[0], "reader"); err != nil {
			t.Errorf("the bound subject signs in again: %v", err)
		}
	}
}

func TestOIDCSubjectBoundUnderAnotherNameIsARefusal(t *testing.T) {
	ctx := context.Background()
	r := newOIDCRig(t, "koncierge-ops")
	if err := r.st.SaveUser(ctx, store.User{Name: "first", Role: "reader", Source: SourceOIDC, Subject: "iss sub-9"}); err != nil {
		t.Fatal(err)
	}
	// What the second of two concurrent sign-ins of one subject under two names finds: the unique index on the subject.
	err := r.st.SaveUser(ctx, store.User{Name: "second", Role: "reader", Source: SourceOIDC, Subject: "iss sub-9"})
	if !errors.Is(err, store.ErrSubjectBound) {
		t.Fatalf("got %v", err)
	}
	if u, _ := r.st.User(ctx, "second"); u.Name != "" {
		t.Errorf("an account was made: %+v", u)
	}
}

func TestOIDCEndpointsAnnouncedAreChecked(t *testing.T) {
	for name, set := range map[string]func(*oidctest.Settings){
		"token over http elsewhere": func(s *oidctest.Settings) { s.TokenEndpoint = "http://idp.example.com/token" },
		"keys over http elsewhere":  func(s *oidctest.Settings) { s.JWKSURI = "http://idp.example.com/keys" },
		"authorize over http":       func(s *oidctest.Settings) { s.AuthorizationEndpoint = "http://idp.example.com/authorize" },
		"forbidden address":         func(s *oidctest.Settings) { s.TokenEndpoint = "https://169.254.169.254/token" },
	} {
		t.Run(name, func(t *testing.T) {
			r := newOIDCRig(t, "koncierge-ops")
			r.srv.Update(set)
			if _, err := r.svc.oidcProvider(context.Background()); !errors.Is(err, ErrOIDCProvider) {
				t.Errorf("got %v", err)
			}
		})
	}
	r := newOIDCRig(t, "koncierge-ops")
	r.srv.Update(func(s *oidctest.Settings) { s.TokenEndpoint = "https://idp.example.com/token" })
	if _, err := r.svc.oidcProvider(context.Background()); err != nil {
		t.Errorf("an https address is refused: %v", err)
	}
}

func TestOIDCRefusalsTellTheirCause(t *testing.T) {
	r := newOIDCRig(t, "koncierge-ops")
	r.srv.Update(func(s *oidctest.Settings) { s.Name = "System" })
	if _, _, err := r.signIn(); !errors.Is(err, ErrOIDCAccount) {
		t.Errorf("reserved name: %v", err)
	}
	r = newOIDCRig(t, "staff")
	if _, _, err := r.signIn(); !errors.Is(err, ErrOIDCDenied) || errors.Is(err, ErrOIDCAccount) {
		t.Errorf("no role: %v", err)
	}
	r = newOIDCRig(t, "koncierge-ops")
	to, flow := r.begin()
	au, _ := url.Parse(to)
	cb, _ := url.Parse("/api/v1/login/oidc/callback?error=access_denied&state=" + au.Query().Get("state"))
	if _, _, err := r.finish(cb, flow); !errors.Is(err, ErrOIDCCancelled) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestOIDCDiscoveryFailureIsKeptTenSeconds(t *testing.T) {
	r := newOIDCRig(t, "koncierge-ops")
	r.srv.Update(func(s *oidctest.Settings) { s.TokenEndpoint = "http://idp.example.com/token" })
	rec := httptest.NewRecorder()
	if _, err := r.svc.Begin(rec, httptest.NewRequest("GET", "/api/v1/login/oidc", nil)); !errors.Is(err, ErrOIDCProvider) {
		t.Fatal(err)
	}
	// The provider is fine again, but the answer is kept until the delay passes on the clock of the service.
	r.srv.Update(func(s *oidctest.Settings) { s.TokenEndpoint = "" })
	r.clk.Advance(oidcFailKept - time.Second)
	if _, err := r.svc.Begin(rec, httptest.NewRequest("GET", "/api/v1/login/oidc", nil)); !errors.Is(err, ErrOIDCProvider) {
		t.Errorf("not kept: %v", err)
	}
	r.clk.Advance(2 * time.Second)
	if _, err := r.svc.Begin(rec, httptest.NewRequest("GET", "/api/v1/login/oidc", nil)); err != nil {
		t.Errorf("after the delay: %v", err)
	}
}
