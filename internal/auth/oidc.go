package auth

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"koncierge/internal/config"
	"koncierge/internal/netsafe"
	"koncierge/internal/store"
)

// oidcTimeout bounds each call to the provider (discovery, keys, code exchange).
const oidcTimeout = 15 * time.Second

// The refusals of the sign-in with an identity provider. A route turns them into short codes: none of them carries a text of the
// provider or a detail of ours (those go to the log and to the audit trail).
var (
	// ErrOIDCFlow: the sign-in that comes back is not one this server started, or it is too old, or it was already finished.
	ErrOIDCFlow = errors.New("oidc: unknown or expired sign-in")
	// ErrOIDCState: the state that comes back is not the one that was sent.
	ErrOIDCState = errors.New("oidc: state mismatch")
	// ErrOIDCProvider: the provider is unreachable, answered an error, or refused the code.
	ErrOIDCProvider = errors.New("oidc: identity provider unavailable or refused")
	// ErrOIDCToken: the ID token does not verify (signature, issuer, audience, date, nonce) or lacks what the account needs.
	ErrOIDCToken = errors.New("oidc: invalid ID token")
	// ErrOIDCNoPassword: an account of an identity provider has no password to confirm.
	ErrOIDCNoPassword = errors.New("this account signs in with an identity provider and has no password to confirm: the change needs the rescue account or a local super administrator")
	// ErrOIDCDenied: the token is good but the person may not sign in: no role, a reserved name, an account of another source,
	// or another subject under the same name.
	ErrOIDCDenied = errors.New("oidc: sign-in not allowed")
	// ErrOIDCAccount is a ErrOIDCDenied that comes from the account itself (name refused or reserved, account of another source,
	// subject bound to another name): no group is at fault. errors.Is(err, ErrOIDCDenied) stays true.
	ErrOIDCAccount = fmt.Errorf("%w: the account is refused", ErrOIDCDenied)
	// ErrOIDCCancelled is a ErrOIDCProvider that the person asked for: the provider came back with an error parameter (access_denied...).
	ErrOIDCCancelled = fmt.Errorf("%w: cancelled at the provider", ErrOIDCProvider)
)

// oidcRuntime is what the discovery gives, kept once it succeeded.
type oidcRuntime struct {
	verifier *oidc.IDTokenVerifier
	conf     oauth2.Config
	client   *http.Client
}

// oidcResult is a verified ID token read for the account: who, and the roles its groups give.
type oidcResult struct {
	Issuer, Subject string
	Name            string
	Groups          []string
	Role            Role            // global; none when only a cluster gives one
	Clusters        map[string]Role // one entry per cluster that has groups of its own
	Origin          Origin          // the groups that gave those roles
}

// oidcHTTPClient talks to the provider through the guarded transport, with the authority of auth.oidc.ca_file besides the system ones,
// and follows redirects within the same origin only.
func oidcHTTPClient(c config.OIDC) (*http.Client, error) {
	tr := netsafe.Transport()
	if c.CAFile != "" {
		pem, err := os.ReadFile(c.CAFile)
		if err != nil {
			return nil, err
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, errors.New("ca_file holds no certificate")
		}
		tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	return &http.Client{Transport: tr, Timeout: oidcTimeout, CheckRedirect: netsafe.SameOrigin}, nil
}

// oidcFailKept is how long a failed discovery is kept: in that time the provider is not asked again and Begin answers at once.
const oidcFailKept = 10 * time.Second

// oidcProvider runs the discovery the first time it is needed: nothing is asked of the provider at the start. One discovery runs at a
// time and the others wait for its result, without the lock held during the network call; a failure is kept oidcFailKept.
func (s *Service) oidcProvider(ctx context.Context) (*oidcRuntime, error) {
	for {
		s.oidcMu.Lock()
		if s.oidcRT != nil {
			rt := s.oidcRT
			s.oidcMu.Unlock()
			return rt, nil
		}
		if s.clock.Now().Before(s.oidcFailUntil) {
			s.oidcMu.Unlock()
			return nil, ErrOIDCProvider
		}
		if w := s.oidcWait; w != nil {
			s.oidcMu.Unlock()
			select {
			case <-w:
				continue
			case <-ctx.Done():
				return nil, ErrOIDCProvider
			}
		}
		w := make(chan struct{})
		s.oidcWait = w
		s.oidcMu.Unlock()

		// The caller that leaves must not cancel the discovery the others wait for: it has its own timeout.
		// The waiters are released even if the discovery panics.
		return func() (rt *oidcRuntime, err error) {
			defer func() {
				s.oidcMu.Lock()
				defer s.oidcMu.Unlock()
				if err == nil && rt != nil {
					s.oidcRT = rt
				} else {
					s.oidcFailUntil = s.clock.Now().Add(oidcFailKept)
				}
				s.oidcWait = nil
				close(w)
			}()
			return s.oidcDiscover(context.WithoutCancel(ctx))
		}()
	}
}

// oidcEndpointOK says whether an address announced by the provider may be used: https, or any scheme on a loopback host, and not
// one that netsafe forbids.
func oidcEndpointOK(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || netsafe.CheckURL(u) != nil {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	host := u.Hostname()
	if ip, err := netip.ParseAddr(host); err == nil {
		return u.Scheme == "http" && ip.IsLoopback()
	}
	return u.Scheme == "http" && strings.EqualFold(host, "localhost")
}

func (s *Service) oidcDiscover(ctx context.Context) (*oidcRuntime, error) {
	c := s.cfg.OIDC
	u, err := url.Parse(c.Issuer)
	if err == nil {
		err = netsafe.CheckURL(u)
	}
	if err != nil {
		s.log.Warn("oidc: issuer refused", "err", err)
		return nil, ErrOIDCProvider
	}
	client, err := oidcHTTPClient(c)
	if err != nil {
		s.log.Warn("oidc: ca_file", "err", err)
		return nil, ErrOIDCProvider
	}
	dctx, cancel := context.WithTimeout(oidc.ClientContext(ctx, client), oidcTimeout)
	defer cancel()
	p, err := oidc.NewProvider(dctx, c.Issuer)
	if err != nil {
		s.log.Warn("oidc: discovery failed", "issuer", c.Issuer, "err", err)
		return nil, ErrOIDCProvider
	}
	var announced struct {
		JWKSURI string `json:"jwks_uri"`
	}
	if err := p.Claims(&announced); err != nil {
		s.log.Warn("oidc: discovery document unreadable", "err", err)
		return nil, ErrOIDCProvider
	}
	ep := p.Endpoint()
	for _, a := range []string{ep.AuthURL, ep.TokenURL, announced.JWKSURI} {
		if !oidcEndpointOK(a) {
			s.log.Warn("oidc: the provider announces an address that is refused", "address", a)
			return nil, ErrOIDCProvider
		}
	}
	scopes := c.Scopes
	if len(scopes) == 0 {
		scopes = []string{oidc.ScopeOpenID, "profile", "email"}
	}
	return &oidcRuntime{
		client:   client,
		verifier: p.Verifier(&oidc.Config{ClientID: c.ClientID, Now: s.clock.Now}),
		conf: oauth2.Config{ClientID: c.ClientID, ClientSecret: c.ClientSecret, Endpoint: ep,
			RedirectURL: c.RedirectURL, Scopes: scopes},
	}, nil
}

// oidcExchange trades the code for the ID token (with the PKCE verifier), verifies it and reads the account from it.
func (s *Service) oidcExchange(ctx context.Context, code, verifier, nonce string) (oidcResult, error) {
	rt, err := s.oidcProvider(ctx)
	if err != nil {
		return oidcResult{}, err
	}
	xctx, cancel := context.WithTimeout(context.WithValue(ctx, oauth2.HTTPClient, rt.client), oidcTimeout)
	defer cancel()
	tok, err := rt.conf.Exchange(xctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		s.log.Warn("oidc: code exchange failed", "err", err)
		return oidcResult{}, ErrOIDCProvider
	}
	raw, _ := tok.Extra("id_token").(string)
	if raw == "" {
		s.log.Warn("oidc: the answer has no ID token")
		return oidcResult{}, ErrOIDCToken
	}
	return s.oidcRead(xctx, rt, raw, nonce)
}

// oidcRead verifies an ID token (signature, issuer, audience, dates by the clock of the service, nonce) and derives the account.
func (s *Service) oidcRead(ctx context.Context, rt *oidcRuntime, raw, nonce string) (oidcResult, error) {
	idt, err := rt.verifier.Verify(ctx, raw)
	if err != nil {
		s.log.Warn("oidc: ID token refused", "err", err)
		return oidcResult{}, ErrOIDCToken
	}
	if nonce == "" || idt.Nonce != nonce {
		s.log.Warn("oidc: ID token refused: nonce")
		return oidcResult{}, ErrOIDCToken
	}
	var claims map[string]json.RawMessage
	if err := idt.Claims(&claims); err != nil {
		return oidcResult{}, ErrOIDCToken
	}
	c := s.cfg.OIDC
	res := oidcResult{Issuer: idt.Issuer, Subject: idt.Subject}
	if res.Issuer == "" || res.Subject == "" {
		return oidcResult{}, ErrOIDCToken
	}
	if err := json.Unmarshal(claims[c.UsernameClaim], &res.Name); err != nil || strings.TrimSpace(res.Name) == "" {
		s.log.Warn("oidc: ID token has no usable name claim", "claim", c.UsernameClaim)
		return oidcResult{}, ErrOIDCToken
	}
	res.Name = strings.TrimSpace(res.Name)
	// An address the provider did not verify may be typed by anyone: it would let a stranger take the name of another person.
	if c.UsernameClaim == "email" {
		var verified bool
		if err := json.Unmarshal(claims["email_verified"], &verified); err != nil || !verified {
			s.log.Warn("oidc: ID token refused: the email is not verified")
			return oidcResult{}, ErrOIDCAccount
		}
	}
	if res.Groups, err = oidcGroups(claims[c.GroupsClaim]); err != nil {
		s.log.Warn("oidc: ID token has a groups claim of an unexpected type", "claim", c.GroupsClaim)
		return oidcResult{}, ErrOIDCToken
	}
	res.Role, res.Clusters = s.oidcRoles(res.Groups)
	res.Origin = s.oidcOrigin(res.Groups)
	return res, nil
}

// oidcNameOK says whether a name may become an account: 1 to 128 of ASCII letters, digits and . _ - @ +. Checked before the case is
// folded, since some letters (the Kelvin sign, the long s) fold to an ASCII one and would take the name of another account.
func oidcNameOK(n string) bool {
	if n == "" || len(n) > 128 {
		return false
	}
	for i := 0; i < len(n); i++ {
		c := n[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '.', c == '_', c == '-', c == '@', c == '+':
		default:
			return false
		}
	}
	return true
}

// oidcGroups reads the groups claim: a list of strings, a single string (a list of one), or nothing.
func oidcGroups(raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err == nil {
		return list, nil
	}
	var one string
	if err := json.Unmarshal(raw, &one); err != nil {
		return nil, err
	}
	return []string{one}, nil
}

// inGroups says whether a group is one of those wanted. The names are compared as strings, case included: a group
// "Ops" is not "ops" (memberOfAny compares DNs and ignores the case).
func inGroups(groups, wanted []string) bool {
	for _, g := range groups {
		if slices.Contains(wanted, g) {
			return true
		}
	}
	return false
}

// oidcRoles gives the global role (operators first, then readers, none otherwise) and the role on each cluster that has groups of its own.
func (s *Service) oidcRoles(groups []string) (Role, map[string]Role) {
	role := RoleNone
	switch {
	case inGroups(groups, s.cfg.OIDC.OperatorGroups):
		role = RoleOperator
	case inGroups(groups, s.cfg.OIDC.ReaderGroups):
		role = RoleReader
	}
	roles := make(map[string]Role, len(s.access))
	for id, a := range s.access {
		switch {
		case inGroups(groups, a.OperatorGroups):
			roles[id] = RoleOperator
		case inGroups(groups, a.ReaderGroups):
			roles[id] = RoleReader
		default:
			roles[id] = RoleNone
		}
	}
	return role, roles
}

// oidcOrigin names the group that gave the global role and the one that gave each role on a cluster: when several groups of the person
// give the same role, the first in the order of the configuration. The same precedence as oidcRoles (operators, then readers).
func (s *Service) oidcOrigin(groups []string) Origin {
	first := func(op, rd []string) string {
		for _, wanted := range [][]string{op, rd} {
			for _, g := range wanted {
				if slices.Contains(groups, g) {
					return g
				}
			}
		}
		return ""
	}
	o := Origin{Group: first(s.cfg.OIDC.OperatorGroups, s.cfg.OIDC.ReaderGroups)}
	for id, a := range s.access {
		if g := first(a.OperatorGroups, a.ReaderGroups); g != "" {
			if o.Clusters == nil {
				o.Clusters = map[string]string{}
			}
			o.Clusters[id] = g
		}
	}
	return o
}

// oidcAllowed says whether the token gives a role anywhere. Like in the directory, the groups of a cluster may give a role to a person
// that no global group reaches.
func (r oidcResult) allowed() bool { return r.Role != RoleNone || hasRole(r.Clusters) }

// A sign-in under way: what the server keeps between the departure of the browser and its return. The cookie only carries the id.
const (
	oidcFlowCookie = "koncierge_oidc_flow"
	oidcFlowTTL    = 10 * time.Minute
	// oidcFlowMax: the oldest leaves when more are started. There is no bound per address: behind a reverse proxy or a NAT everyone
	// has the same one. A flow lives ten minutes and weighs a few hundred bytes: pushing a live one out takes over 30 starts a second.
	oidcFlowMax = 20000
	// oidcFlowPath is the path of the routes that read the cookie: the start of the sign-in and its callback.
	oidcFlowPath = "/api/v1/login/oidc"
)

type oidcFlow struct {
	state, nonce, verifier string
	expires                time.Time
}

// oidcFlowStore keeps the flows in memory: lost at a restart (the person signs in again), bounded, each one used once.
type oidcFlowStore struct {
	mu    sync.Mutex
	flows map[string]oidcFlow
	order []string // ids, oldest first
	max   int      // the bound; 0 means oidcFlowMax (a test lowers it)
}

func (f *oidcFlowStore) limit() int {
	if f.max > 0 {
		return f.max
	}
	return oidcFlowMax
}

func (f *oidcFlowStore) add(id string, fl oidcFlow, now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.flows == nil {
		f.flows = map[string]oidcFlow{}
	}
	// Those past their end go first, then the oldest if the bound is reached.
	kept := f.order[:0]
	for _, k := range f.order {
		if o, ok := f.flows[k]; ok && now.Before(o.expires) {
			kept = append(kept, k)
		} else {
			delete(f.flows, k)
		}
	}
	f.order = kept
	for len(f.order) >= f.limit() {
		delete(f.flows, f.order[0])
		f.order = f.order[1:]
	}
	f.flows[id] = fl
	f.order = append(f.order, id)
}

// take finds a flow and destroys it, whatever follows: a flow is used once.
func (f *oidcFlowStore) take(id string, now time.Time) (oidcFlow, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fl, ok := f.flows[id]
	if !ok {
		return oidcFlow{}, false
	}
	delete(f.flows, id)
	if i := slices.Index(f.order, id); i >= 0 {
		f.order = slices.Delete(f.order, i, i+1)
	}
	return fl, now.Before(fl.expires)
}

// oidcSecure says whether the cookies get the Secure attribute: by the scheme of redirect_url, because the navigation that comes back from
// the provider is a GET with no Origin.
func (s *Service) oidcSecure() bool {
	u, err := url.Parse(s.cfg.OIDC.RedirectURL)
	return err == nil && u.Scheme == "https"
}

func (s *Service) oidcFlowCookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{Name: oidcFlowCookie, Value: value, Path: oidcFlowPath, MaxAge: maxAge, HttpOnly: true,
		Secure: s.oidcSecure(), SameSite: http.SameSiteLaxMode}
}

// Begin starts a sign-in: it keeps a flow (state, nonce, PKCE verifier) for ten minutes, sets the cookie that names it and returns the
// address of the provider to send the browser to.
func (s *Service) Begin(w http.ResponseWriter, r *http.Request) (string, error) {
	if s.cfg.Mode != ModeOIDC {
		return "", ErrOIDCDenied
	}
	rt, err := s.oidcProvider(r.Context())
	if err != nil {
		return "", err
	}
	id, state, nonce, verifier := RandomToken(24), RandomToken(24), RandomToken(24), oauth2.GenerateVerifier()
	s.oidcFlows.add(id, oidcFlow{state: state, nonce: nonce, verifier: verifier, expires: s.clock.Now().Add(oidcFlowTTL)}, s.clock.Now())
	http.SetCookie(w, s.oidcFlowCookie(id, int(oidcFlowTTL.Seconds())))
	opts := []oauth2.AuthCodeOption{oauth2.S256ChallengeOption(verifier), oidc.Nonce(nonce)}
	if r.URL.Query().Get("other") == "1" {
		// "Sign in with another account": the provider offers the choice instead of reusing its session.
		opts = append(opts, oauth2.SetAuthURLParam("prompt", "select_account"))
	}
	return rt.conf.AuthCodeURL(state, opts...), nil
}

// Finish ends a sign-in at the return of the browser: the flow is found and destroyed first, the state compared, the code exchanged, the
// token verified, the roles derived and the account bound to the person (issuer and sub) at the first sign-in. The session is then opened.
// The errors are the ErrOIDC ones; what the provider said and what failed inside goes to the log and the audit trail only.
func (s *Service) Finish(ctx context.Context, w http.ResponseWriter, r *http.Request) (User, error) {
	if s.cfg.Mode != ModeOIDC {
		return User{}, ErrOIDCDenied
	}
	// A return with no cookie or an unknown flow costs nothing to forge: the application log only, never the audit trail.
	noise := func(why string) (User, error) {
		s.log.Debug("oidc: callback refused", "why", why, "client", clientIP(r))
		return User{}, ErrOIDCFlow
	}
	fail := func(who string, err error, why string) (User, error) {
		s.st.Audit(ctx, who, "login.failure", clientIP(r), "oidc: "+why)
		return User{}, err
	}
	// The cookie goes whatever comes next.
	http.SetCookie(w, s.oidcFlowCookie("", -1))
	c, err := r.Cookie(oidcFlowCookie)
	if err != nil || c.Value == "" {
		return noise("no flow")
	}
	flow, ok := s.oidcFlows.take(c.Value, s.clock.Now())
	if !ok {
		return noise("unknown, expired or used flow")
	}
	q := r.URL.Query()
	if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(flow.state)) != 1 {
		// No person is known yet and a loop of them would fill the audit trail: the application log only.
		_, _ = noise("state mismatch")
		return User{}, ErrOIDCState
	}
	if q.Get("error") != "" || q.Get("code") == "" {
		// Still no person known, and a return of this kind is made at will from a sign-in just started: the application log only.
		s.log.Warn("oidc: the provider returned an error", "error", q.Get("error"), "client", clientIP(r))
		if q.Get("error") != "" {
			return User{}, ErrOIDCCancelled
		}
		return User{}, ErrOIDCProvider
	}
	res, err := s.oidcExchange(ctx, q.Get("code"), flow.verifier, flow.nonce)
	if err != nil {
		if errors.Is(err, ErrOIDCProvider) {
			// A made-up code is refused by the provider: the same noise, the application log only.
			s.log.Warn("oidc: the exchange of the code failed", "client", clientIP(r))
			return User{}, err
		}
		// A token that the provider gave and that does not verify is no noise: the audit trail keeps it.
		return fail("oidc", err, "token")
	}
	if !oidcNameOK(res.Name) {
		s.log.Warn("oidc sign-in refused: the name has characters outside the allowed ones")
		return fail("oidc", ErrOIDCAccount, "name not allowed")
	}
	name := strings.ToLower(res.Name)
	// The rescue name is held back too: an account of that name would shut the rescue door for good (openRescue refuses it). The audit
	// line is written for the provider, not for the reserved name, which anyone could make fail.
	if ReservedName(name) || name == RescueName {
		s.log.Warn("oidc sign-in refused: the name is reserved", "user", name)
		return fail("oidc", ErrOIDCAccount, "reserved name: "+name)
	}
	subject := res.Issuer + " " + res.Subject
	users, err := s.st.Users(ctx)
	if err != nil {
		return User{}, err
	}
	var existing *store.User
	for i := range users {
		if users[i].Subject == subject && !strings.EqualFold(users[i].Name, name) {
			s.log.Warn("oidc sign-in refused: the subject is bound to another name", "user", name, "bound", users[i].Name)
			return fail(name, ErrOIDCAccount, "subject bound to another name")
		}
		if !strings.EqualFold(users[i].Name, name) {
			continue
		}
		if users[i].Source != SourceOIDC {
			s.log.Warn("oidc sign-in refused: an account of another source has that name", "user", name)
			return fail(name, ErrOIDCAccount, "account of another source")
		}
		if users[i].Subject != "" && users[i].Subject != subject {
			s.log.Warn("oidc sign-in refused: the account is bound to another subject", "user", name)
			return fail(name, ErrOIDCAccount, "another subject")
		}
		existing = &users[i]
		name = users[i].Name
	}
	if !res.allowed() {
		if existing != nil && existing.Source == SourceOIDC && existing.Subject == subject {
			// Removed from every group: what this person holds with the old role ends, then the refusal.
			if err := s.st.DeleteUserSessions(ctx, name, ""); err != nil {
				return User{}, err
			}
			if err := s.st.DeleteUserTokens(ctx, name); err != nil {
				return User{}, err
			}
		}
		return fail(name, ErrOIDCDenied, "no role")
	}
	u := directoryUser(name, res.Role, res.Clusters, inGroups(res.Groups, s.exemptNow().Groups))
	u.Source, u.Subject = SourceOIDC, subject
	if existing != nil {
		before, err := s.st.UserClusterRoles(ctx, name)
		if err != nil {
			return User{}, err
		}
		if existing.Role != u.Role || !maps.Equal(before, u.Clusters) {
			// The sessions opened with the previous roles end.
			if err := s.st.DeleteUserSessions(ctx, name, ""); err != nil {
				return User{}, err
			}
		}
	}
	if err := s.st.SaveUser(ctx, u); err != nil {
		if errors.Is(err, store.ErrSubjectBound) {
			s.log.Warn("oidc sign-in refused: the account is bound to another subject", "user", name)
			return fail(name, ErrOIDCAccount, "another subject")
		}
		return User{}, err
	}
	return s.openFrom(ctx, w, r, u, res.Origin)
}

// Origin says which groups of the identity provider gave the roles of a session: the one of the global role, and the one of each role
// on a cluster that has groups of its own. It is kept with the session, so that the menu of the account can say where the role comes from.
type Origin struct {
	Group    string            `json:"g,omitempty"`
	Clusters map[string]string `json:"c,omitempty"`
}

func (o Origin) encode() string {
	if o.Group == "" && len(o.Clusters) == 0 {
		return ""
	}
	b, _ := json.Marshal(o)
	return string(b)
}

func decodeOrigin(raw string) Origin {
	var o Origin
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &o)
	}
	return o
}
