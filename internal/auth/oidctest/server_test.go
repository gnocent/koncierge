package oidctest

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

type flow struct {
	t      *testing.T
	s      *Server
	client *http.Client
}

func newFlow(t *testing.T) *flow {
	s := Start(t)
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &flow{t: t, s: s, client: c}
}

func (f *flow) getJSON(u string, into any) {
	f.t.Helper()
	resp, err := f.client.Get(u)
	if err != nil {
		f.t.Fatal(err)
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(into); err != nil {
		f.t.Fatal(err)
	}
}

// code plays the browser: authorize, then read the code off the redirect.
func (f *flow) code(verifier, nonce string) string {
	f.t.Helper()
	q := url.Values{"response_type": {"code"}, "client_id": {ClientID}, "redirect_uri": {"http://localhost/cb"},
		"state": {"st-1"}, "nonce": {nonce}, "code_challenge": {PKCEChallenge(verifier)}, "code_challenge_method": {"S256"}}
	resp, err := f.client.Get(f.s.URL + "/authorize?" + q.Encode())
	if err != nil {
		f.t.Fatal(err)
	}
	resp.Body.Close()
	loc, err := resp.Location()
	if resp.StatusCode != http.StatusFound || err != nil {
		f.t.Fatalf("authorize: %d %v", resp.StatusCode, err)
	}
	if loc.Query().Get("state") != "st-1" || loc.Host != "localhost" {
		f.t.Fatalf("redirect %s", loc)
	}
	return loc.Query().Get("code")
}

func (f *flow) exchange(code, verifier string) (int, map[string]any) {
	f.t.Helper()
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier}, "redirect_uri": {"http://localhost/cb"}}
	req, _ := http.NewRequest(http.MethodPost, f.s.URL+"/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(ClientID, ClientSecret)
	resp, err := f.client.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		f.t.Fatal(err)
	}
	return resp.StatusCode, out
}

// verify checks the RS256 signature of a JWT with the key published at jwks_uri and returns its claims.
func (f *flow) verify(jwt string) map[string]any {
	f.t.Helper()
	var disc map[string]any
	f.getJSON(f.s.URL+"/.well-known/openid-configuration", &disc)
	var jwks struct {
		Keys []struct{ Kid, N, E string }
	}
	f.getJSON(disc["jwks_uri"].(string), &jwks)
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 || len(jwks.Keys) != 1 {
		f.t.Fatalf("jwt %q, %d keys", jwt, len(jwks.Keys))
	}
	n, _ := base64.RawURLEncoding.DecodeString(jwks.Keys[0].N)
	e, _ := base64.RawURLEncoding.DecodeString(jwks.Keys[0].E)
	pub := &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], sig); err != nil {
		return nil
	}
	body, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var claims map[string]any
	if err := json.Unmarshal(body, &claims); err != nil {
		f.t.Fatal(err)
	}
	return claims
}

func TestFlow(t *testing.T) {
	f := newFlow(t)
	f.s.Update(func(s *Settings) { s.Groups = []string{"kafka-operators"} })
	var disc map[string]any
	f.getJSON(f.s.URL+"/.well-known/openid-configuration", &disc)
	if disc["issuer"] != f.s.URL || disc["token_endpoint"] != f.s.URL+"/token" {
		t.Fatalf("discovery: %v", disc)
	}
	code := f.code("verifier-1", "n-1")
	status, tok := f.exchange(code, "verifier-1")
	if status != http.StatusOK {
		t.Fatalf("token: %d %v", status, tok)
	}
	claims := f.verify(tok["id_token"].(string))
	if claims == nil {
		t.Fatal("signature does not verify with the published key")
	}
	if claims["iss"] != f.s.URL || claims["sub"] != "sub-alice" || claims["aud"] != ClientID ||
		claims["nonce"] != "n-1" || claims["preferred_username"] != "alice" {
		t.Errorf("claims: %v", claims)
	}
	if g, _ := claims["groups"].([]any); len(g) != 1 || g[0] != "kafka-operators" {
		t.Errorf("groups: %v", claims["groups"])
	}
	if int64(claims["iat"].(float64)) != Epoch.Unix() || int64(claims["exp"].(float64)) != Epoch.Add(10*time.Minute).Unix() {
		t.Errorf("dates: iat %v exp %v", claims["iat"], claims["exp"])
	}
}

func TestCodeIsSingleUseAndBoundToItsVerifier(t *testing.T) {
	f := newFlow(t)
	if status, _ := f.exchange(f.code("v", "n"), "other"); status != http.StatusBadRequest {
		t.Errorf("wrong verifier: %d", status)
	}
	code := f.code("v", "n")
	if status, _ := f.exchange(code, "v"); status != http.StatusOK {
		t.Fatalf("first exchange: %d", status)
	}
	if status, _ := f.exchange(code, "v"); status != http.StatusBadRequest {
		t.Errorf("replayed code: %d", status)
	}
	// A refused attempt spends the code too.
	spent := f.code("v", "n")
	f.exchange(spent, "wrong")
	if status, _ := f.exchange(spent, "v"); status != http.StatusBadRequest {
		t.Errorf("code after a wrong verifier: %d", status)
	}
}

func TestSettings(t *testing.T) {
	f := newFlow(t)
	foreign := NewKey(t)
	later := Epoch.Add(48 * time.Hour)
	f.s.Update(func(s *Settings) {
		s.Subject, s.Name, s.Audience, s.Lifetime = "sub-x", "xavier", "other", time.Hour
		s.NameClaim, s.GroupsClaim, s.Groups = "email", "roles", []string{"a", "b"}
		s.Now, s.SigningKey = func() time.Time { return later }, foreign
	})
	_, tok := f.exchange(f.code("v", "n"), "v")
	jwt := tok["id_token"].(string)
	if f.verify(jwt) != nil {
		t.Fatal("a token signed by a foreign key verifies with the published one")
	}
	body, _ := base64.RawURLEncoding.DecodeString(strings.Split(jwt, ".")[1])
	var c map[string]any
	if err := json.Unmarshal(body, &c); err != nil {
		t.Fatal(err)
	}
	if c["sub"] != "sub-x" || c["aud"] != "other" || c["email"] != "xavier" || c["roles"] == nil ||
		int64(c["iat"].(float64)) != later.Unix() || int64(c["exp"].(float64)) != later.Add(time.Hour).Unix() {
		t.Errorf("claims: %v", c)
	}
}
