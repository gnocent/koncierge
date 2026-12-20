// Package oidctest is a minimal OpenID Connect provider for tests (and, through New, for the recette tool recette/oidc-faux): discovery, keys, the
// authorization endpoint (redirects back with a code and the state), and the token endpoint
// (checks the PKCE verifier, refuses a code already exchanged, signs an RS256 ID token). The token
// is signed by hand with the standard library, and every date in it comes from the injected clock,
// never from the real time. The real providers are exercised by hand against Keycloak.
package oidctest

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"testing"
	"time"
)

// Account is a simulated person of the provider: who the next token is about, when Server.Accounts is set.
type Account struct {
	Subject, Name string
	Groups        []string
}

// Fixed values of the test provider.
const (
	ClientID     = "koncierge"
	ClientSecret = "client-secret"
	KeyID        = "test-key"
)

// Epoch is the default instant of the provider's clock: a fixed date, so that no token depends on the real time.
var Epoch = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

// Settings is what the provider puts in the next ID tokens; a test changes it with Server.Update.
type Settings struct {
	Subject string   // sub, "sub-alice" by default
	Name    string   // value of the NameClaim claim, "alice" by default
	Groups  []string // value of the GroupsClaim claim
	// Audience is aud, the client id by default.
	Audience string
	// Lifetime is exp minus iat, 10 minutes by default.
	Lifetime time.Duration
	// NameClaim and GroupsClaim name the claims, preferred_username and groups by default.
	NameClaim, GroupsClaim string
	// EmailVerified is the email_verified claim, written as it is (a bool, a string...); nil leaves the claim out.
	EmailVerified any
	// Now is the clock of iat and exp, fixed at Epoch by default. Never the real time.
	Now func() time.Time
	// SigningKey signs the tokens; the key published is not it when a test puts a foreign key here.
	SigningKey *rsa.PrivateKey
	// Issuer overrides iss (the URL of the provider by default).
	Issuer string
	// AuthorizationEndpoint, TokenEndpoint and JWKSURI override the addresses announced by the discovery (the provider's own by default).
	AuthorizationEndpoint, TokenEndpoint, JWKSURI string
}

// Server is a running test provider.
type Server struct {
	URL          string // the issuer
	ClientID     string
	ClientSecret string

	key *rsa.PrivateKey // the one whose public part is published

	mu       sync.Mutex
	settings Settings
	codes    map[string]*grant
	prompt   string
	used     map[string]bool
	accounts []Account
	srv      *http.Server
}

type grant struct {
	challenge, nonce, redirect, client string
}

// NewKey generates an RSA key, for Settings.SigningKey (a key the provider does not publish).
func NewKey(tb testing.TB) *rsa.PrivateKey {
	tb.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		tb.Fatal(err)
	}
	return k
}

// Start runs a provider for alice, with a key of its own, on a free local port; it stops with the test. Its clock is fixed at Epoch.
func Start(tb testing.TB) *Server {
	tb.Helper()
	s, err := New("127.0.0.1:0")
	if err != nil {
		tb.Fatal(err)
	}
	s.Update(func(st *Settings) { st.Now = func() time.Time { return Epoch } })
	tb.Cleanup(s.Close)
	return s
}

// New runs a provider for alice on addr, with a key generated now and kept in memory, on the real clock. The caller stops it with Close.
// The issuer is "http://" and the address actually listened on.
func New(addr string) (*Server, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	s := &Server{ClientID: ClientID, ClientSecret: ClientSecret, key: key,
		codes: map[string]*grant{}, used: map[string]bool{}}
	s.settings = Settings{Subject: "sub-alice", Name: "alice", Lifetime: 10 * time.Minute,
		NameClaim: "preferred_username", GroupsClaim: "groups", Now: time.Now}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", s.discovery)
	mux.HandleFunc("/keys", s.keys)
	mux.HandleFunc("/authorize", s.authorize)
	mux.HandleFunc("/token", s.token)
	s.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	s.URL = "http://" + ln.Addr().String()
	go func() { _ = s.srv.Serve(ln) }()
	return s, nil
}

// Close stops the provider.
func (s *Server) Close() { _ = s.srv.Close() }

// SetAccounts gives the provider simulated people. The authorization endpoint then signs in the account of the `account` parameter (an
// index), or the one chosen last (the first at first); with prompt=select_account and no `account` parameter it shows the list instead.
func (s *Server) SetAccounts(a []Account) {
	s.mu.Lock()
	s.accounts = a
	s.mu.Unlock()
	if len(a) > 0 {
		s.use(a[0])
	}
}

func (s *Server) use(a Account) {
	s.Update(func(st *Settings) { st.Subject, st.Name, st.Groups = a.Subject, a.Name, a.Groups })
}

// Update changes the settings of the next tokens.
func (s *Server) Update(f func(*Settings)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(&s.settings)
}

// PublicKey is the key published at the keys endpoint.
// LastPrompt is the prompt parameter of the last authorization request, empty when it had none.
func (s *Server) LastPrompt() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.prompt
}

func (s *Server) PublicKey() *rsa.PublicKey { return &s.key.PublicKey }

// Issued reports how many codes the authorization endpoint gave and how many were exchanged.
func (s *Server) Issued() (given, exchanged int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.codes), len(s.used)
}

func (s *Server) discovery(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	iss, st := s.settings.Issuer, s.settings
	s.mu.Unlock()
	if iss == "" {
		iss = s.URL
	}
	pick := func(set, def string) string {
		if set != "" {
			return set
		}
		return s.URL + def
	}
	writeJSON(w, map[string]any{
		"issuer":                                iss,
		"authorization_endpoint":                pick(st.AuthorizationEndpoint, "/authorize"),
		"token_endpoint":                        pick(st.TokenEndpoint, "/token"),
		"jwks_uri":                              pick(st.JWKSURI, "/keys"),
		"response_types_supported":              []string{"code"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
		"code_challenge_methods_supported":      []string{"S256"},
	})
}

func (s *Server) keys(w http.ResponseWriter, _ *http.Request) {
	pub := s.key.PublicKey
	writeJSON(w, map[string]any{"keys": []map[string]string{{
		"kty": "RSA", "use": "sig", "alg": "RS256", "kid": KeyID,
		"n": b64(pub.N.Bytes()), "e": b64(big.NewInt(int64(pub.E)).Bytes()),
	}}})
}

// authorize sends the browser back to redirect_uri with a code and the state.
func (s *Server) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	redirect := q.Get("redirect_uri")
	switch {
	case q.Get("response_type") != "code", q.Get("client_id") != s.ClientID, redirect == "",
		q.Get("code_challenge") == "", q.Get("code_challenge_method") != "S256":
		http.Error(w, "invalid_request", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	accounts := s.accounts
	s.prompt = q.Get("prompt")
	s.mu.Unlock()
	if len(accounts) > 0 {
		if i, err := strconv.Atoi(q.Get("account")); err == nil && i >= 0 && i < len(accounts) {
			s.use(accounts[i])
		} else if q.Get("prompt") == "select_account" {
			s.chooser(w, r, accounts)
			return
		}
	}
	code := random()
	s.mu.Lock()
	s.codes[code] = &grant{challenge: q.Get("code_challenge"), nonce: q.Get("nonce"), redirect: redirect, client: q.Get("client_id")}
	s.mu.Unlock()
	u, err := url.Parse(redirect)
	if err != nil {
		http.Error(w, "invalid_request", http.StatusBadRequest)
		return
	}
	v := u.Query()
	v.Set("code", code)
	if st := q.Get("state"); st != "" {
		v.Set("state", st)
	}
	u.RawQuery = v.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

// chooser is the page of the people, shown when the client asks for another account.
func (s *Server) chooser(w http.ResponseWriter, r *http.Request, accounts []Account) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, "<!doctype html><meta charset=utf-8><title>Fake identity provider</title><h1>Choose an account</h1><ul>")
	for i, a := range accounts {
		q := r.URL.Query()
		q.Set("account", strconv.Itoa(i))
		fmt.Fprintf(w, `<li><a href="/authorize?%s" data-testid="account-%d">%s</a> (%s)</li>`,
			html.EscapeString(q.Encode()), i, html.EscapeString(a.Name), html.EscapeString(fmt.Sprint(a.Groups)))
	}
	fmt.Fprint(w, "</ul>")
}

func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	fail := func(code string) {
		w.WriteHeader(http.StatusBadRequest)
		writeJSON(w, map[string]string{"error": code})
	}
	if r.Method != http.MethodPost || r.ParseForm() != nil || r.PostForm.Get("grant_type") != "authorization_code" {
		fail("invalid_request")
		return
	}
	id, secret, basic := r.BasicAuth()
	if !basic {
		id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	if id != s.ClientID || secret != s.ClientSecret {
		w.WriteHeader(http.StatusUnauthorized)
		writeJSON(w, map[string]string{"error": "invalid_client"})
		return
	}
	code := r.PostForm.Get("code")
	s.mu.Lock()
	g, known := s.codes[code]
	spent := s.used[code]
	if known {
		s.used[code] = true
	}
	st := s.settings
	s.mu.Unlock()
	sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	switch {
	case !known || spent:
		fail("invalid_grant")
		return
	case g.client != id, g.redirect != r.PostForm.Get("redirect_uri"), b64(sum[:]) != g.challenge:
		fail("invalid_grant")
		return
	}
	iss := st.Issuer
	if iss == "" {
		iss = s.URL
	}
	aud := st.Audience
	if aud == "" {
		aud = s.ClientID
	}
	now := st.Now()
	claims := map[string]any{
		"iss": iss, "sub": st.Subject, "aud": aud,
		"iat": now.Unix(), "exp": now.Add(st.Lifetime).Unix(),
		st.NameClaim: st.Name, st.GroupsClaim: st.Groups,
	}
	if g.nonce != "" {
		claims["nonce"] = g.nonce
	}
	if st.EmailVerified != nil {
		claims["email_verified"] = st.EmailVerified
	}
	key := st.SigningKey
	if key == nil {
		key = s.key
	}
	idToken, err := sign(key, claims)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"access_token": random(), "token_type": "Bearer", "expires_in": int(st.Lifetime.Seconds()), "id_token": idToken})
}

// sign makes an RS256 JWT by hand.
func sign(key *rsa.PrivateKey, claims map[string]any) (string, error) {
	head, err := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": KeyID})
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	input := b64(head) + "." + b64(body)
	sum := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return input + "." + b64(sig), nil
}

// PKCEChallenge is the S256 challenge of a verifier, for the tests that play the client.
func PKCEChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return b64(sum[:])
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func random() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
