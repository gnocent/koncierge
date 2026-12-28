package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// bearerEnv is a local server with the MCP server on, and a route behind
// HandleBearer that answers who calls it.
func bearerEnv(t *testing.T) *env {
	e := newEnv(t, authConfig(auth.ModeLocal), Options{Assistant: AssistantInfo{MCP: true}})
	e.srv.HandleBearer("POST /mcp", func(w http.ResponseWriter, r *http.Request) {
		u := e.srv.User(r)
		WriteJSON(w, http.StatusOK, map[string]string{"user": u.Name, "role": string(u.Role)})
	})
	return e
}

func (e *env) createToken(cookie *http.Cookie, csrf, name string) TokenCreated {
	e.t.Helper()
	rec := e.do(call{method: "POST", path: "/api/v1/me/tokens", body: `{"name":"` + name + `"}`, cookie: cookie, csrf: csrf})
	if rec.Code != http.StatusCreated {
		e.t.Fatalf("create token: %d %s", rec.Code, rec.Body.String())
	}
	var tc TokenCreated
	json.Unmarshal(rec.Body.Bytes(), &tc)
	return tc
}

func (e *env) mcp(token string) (int, string) {
	h := map[string]string{"Content-Type": "application/json"}
	if token != "" {
		h["Authorization"] = "Bearer " + token
	}
	rec := e.do(call{method: "POST", path: "/mcp", body: `{}`, header: h})
	return rec.Code, rec.Body.String()
}

func TestTokens(t *testing.T) {
	e := bearerEnv(t)
	e.addLocal("alice", auth.RoleOperator)
	e.addLocal("bob", auth.RoleReader)
	alice, acsrf, _ := e.login("alice", testPassword)
	bob, bcsrf, _ := e.login("bob", testPassword)

	if info := e.session(alice); info.Assistant == nil || !info.Assistant.MCP || info.Assistant.Panel {
		t.Errorf("session: %+v", info.Assistant)
	}
	if rec := e.do(call{method: "POST", path: "/api/v1/me/tokens", body: `{"name":" "}`, cookie: alice, csrf: acsrf}); rec.Code != 400 {
		t.Errorf("empty name: %d", rec.Code)
	}
	tc := e.createToken(alice, acsrf, "claude")
	if !strings.HasPrefix(tc.Secret, auth.TokenPrefix) || tc.Name != "claude" || tc.ExpiresMs != t0.Add(auth.TokenLifetime).UnixMilli() {
		t.Errorf("created: %+v", tc)
	}
	// Only the hash is stored.
	var n int
	e.st.Meta.QueryRow(`SELECT count(*) FROM api_token WHERE token_hash = ?`, tc.Secret).Scan(&n)
	if n != 0 {
		t.Error("the token itself is stored")
	}
	if code, body := e.mcp(tc.Secret); code != 200 || !strings.Contains(body, `"user":"alice"`) || !strings.Contains(body, `"role":"operator"`) {
		t.Errorf("bearer: %d %s", code, body)
	}
	for name, tok := range map[string]string{"none": "", "unknown": auth.TokenPrefix + "nope", "session-like": "abc"} {
		if code, _ := e.mcp(tok); code != 401 {
			t.Errorf("%s: %d", name, code)
		}
	}
	// A token does not open the routes of the sessions.
	rec := e.do(call{method: "GET", path: "/api/v1/me/tokens", header: map[string]string{"Authorization": "Bearer " + tc.Secret}})
	if rec.Code != 401 {
		t.Errorf("token on a session route: %d", rec.Code)
	}
	// A page of another site cannot use it either.
	rec = e.do(call{method: "POST", path: "/mcp", body: `{}`, header: map[string]string{"Content-Type": "application/json",
		"Authorization": "Bearer " + tc.Secret, "Origin": "https://evil.example"}})
	if rec.Code != 403 {
		t.Errorf("cross-site: %d", rec.Code)
	}

	// The reader's token carries the reader role; each sees only its tokens.
	tb := e.createToken(bob, bcsrf, "bob's")
	if code, body := e.mcp(tb.Secret); code != 200 || !strings.Contains(body, `"role":"reader"`) {
		t.Errorf("reader bearer: %d %s", code, body)
	}
	var list []store.Token
	rec = e.do(call{method: "GET", path: "/api/v1/me/tokens", cookie: bob})
	json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list) != 1 || list[0].Name != "bob's" || strings.Contains(rec.Body.String(), "hash") {
		t.Errorf("bob's list: %s", rec.Body.String())
	}
	if rec := e.do(call{method: "DELETE", path: "/api/v1/me/tokens/" + strconv.FormatInt(tc.ID, 10), cookie: bob, csrf: bcsrf}); rec.Code != 404 {
		t.Errorf("revoking another's token: %d", rec.Code)
	}

	// The role is read at each call.
	if err := e.st.SaveUser(context.Background(), store.User{Name: "bob", Role: string(auth.RoleOperator), Source: auth.SourceLocal}); err != nil {
		t.Fatal(err)
	}
	if _, body := e.mcp(tb.Secret); !strings.Contains(body, `"role":"operator"`) {
		t.Errorf("role not read again: %s", body)
	}

	// Revoked, then expired.
	if rec := e.do(call{method: "DELETE", path: "/api/v1/me/tokens/" + strconv.FormatInt(tc.ID, 10), cookie: alice, csrf: acsrf}); rec.Code != 204 {
		t.Errorf("revoke: %d %s", rec.Code, rec.Body.String())
	}
	if code, _ := e.mcp(tc.Secret); code != 401 {
		t.Errorf("revoked token: %d", code)
	}
	// A change of password revokes the tokens of the account.
	tp := e.createToken(alice, acsrf, "before the password")
	if rec := e.do(call{method: "PUT", path: "/api/v1/me/password", body: `{"old":"` + testPassword + `","new":"another long password"}`, cookie: alice, csrf: acsrf}); rec.Code != 204 {
		t.Fatalf("password: %d %s", rec.Code, rec.Body.String())
	}
	if code, _ := e.mcp(tp.Secret); code != 401 {
		t.Errorf("token after a change of password: %d", code)
	}
	e.clk.Advance(auth.TokenLifetime + time.Second)
	if code, _ := e.mcp(tb.Secret); code != 401 {
		t.Errorf("expired token: %d", code)
	}
	entries, _ := e.st.Audits(context.Background(), 10, 0)
	var actions []string
	for _, en := range entries {
		actions = append(actions, en.Action)
	}
	if got := strings.Join(actions, ","); !strings.Contains(got, "token.revoke") || strings.Count(got, "token.create") != 3 {
		t.Errorf("audit: %s", got)
	}
}

func TestTokensOffByDefault(t *testing.T) {
	e := localEnv(t)
	e.addLocal("alice", auth.RoleOperator)
	alice, _, _ := e.login("alice", testPassword)
	if info := e.session(alice); info.Assistant != nil {
		t.Errorf("assistant announced while off: %+v", info.Assistant)
	}
	if rec := e.do(call{method: "GET", path: "/api/v1/me/tokens", cookie: alice}); rec.Code != 404 {
		t.Errorf("token routes while off: %d", rec.Code)
	}
}

func TestBearerModeNone(t *testing.T) {
	e := newEnv(t, authConfig(auth.ModeNone), Options{Assistant: AssistantInfo{MCP: true}})
	e.srv.HandleBearer("POST /mcp", func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, http.StatusOK, map[string]string{"user": e.srv.User(r).Name})
	})
	if code, body := e.mcp(""); code != 200 || !strings.Contains(body, "anonymous") {
		t.Errorf("mode none: %d %s", code, body)
	}
	if rec := e.do(call{method: "POST", path: "/api/v1/me/tokens", body: `{"name":"x"}`}); rec.Code != 400 {
		t.Errorf("token in mode none: %d", rec.Code)
	}
}

// Expired tokens, not yet purged, do not count toward the bound.
func TestTokensBoundIgnoresExpired(t *testing.T) {
	e := bearerEnv(t)
	e.addLocal("alice", auth.RoleOperator)
	alice, acsrf, _ := e.login("alice", testPassword)
	ctx, now := context.Background(), e.clk.Now().UnixMilli()
	add := func(n int, expiresMs int64) {
		for i := 0; i < n; i++ {
			if _, err := e.st.CreateToken(ctx, store.Token{Hash: strconv.FormatInt(expiresMs, 10) + "-" + strconv.Itoa(i), User: "alice", Name: "t", CreatedMs: now, ExpiresMs: expiresMs}); err != nil {
				t.Fatal(err)
			}
		}
	}
	add(store.MaxTokens, now)
	e.createToken(alice, acsrf, "after expired ones")
	add(store.MaxTokens-1, now+3600_000)
	if rec := e.do(call{method: "POST", path: "/api/v1/me/tokens", body: `{"name":"one too many"}`, cookie: alice, csrf: acsrf}); rec.Code != http.StatusConflict {
		t.Errorf("past the bound: %d %s", rec.Code, rec.Body.String())
	}
}

// The setup of the assistant goes to the sessions only, in mode none to
// everybody (everybody is an operator there).
func TestSessionHidesAssistantFromAnonymous(t *testing.T) {
	e := newEnv(t, authConfig(auth.ModeLocal), Options{Assistant: AssistantInfo{Panel: true, MCP: true, Models: []ModelInfo{{Name: "m", Label: "M"}}}})
	if info := e.session(nil); info.Authenticated || info.Assistant != nil {
		t.Errorf("anonymous: %+v", info)
	}
	e.addLocal("alice", auth.RoleReader)
	alice, _, _ := e.login("alice", testPassword)
	if info := e.session(alice); info.Assistant == nil || len(info.Assistant.Models) != 1 {
		t.Errorf("session: %+v", info.Assistant)
	}
	none := newEnv(t, authConfig(auth.ModeNone), Options{Assistant: AssistantInfo{Panel: true}})
	if info := none.session(nil); info.Assistant == nil || !info.Assistant.Panel {
		t.Errorf("mode none: %+v", info.Assistant)
	}
}

// The session carries dictation only when a transcription is configured.
func TestSessionSaysSpeech(t *testing.T) {
	on := newEnv(t, authConfig(auth.ModeNone), Options{Assistant: AssistantInfo{Panel: true, Speech: true}})
	if info := on.session(nil); info.Assistant == nil || !info.Assistant.Speech {
		t.Errorf("with a voice: %+v", info.Assistant)
	}
	off := newEnv(t, authConfig(auth.ModeNone), Options{Assistant: AssistantInfo{Panel: true}})
	if info := off.session(nil); info.Assistant == nil || info.Assistant.Speech {
		t.Errorf("without: %+v", info.Assistant)
	}
}

func TestSessionSaysDictation(t *testing.T) {
	on := newEnv(t, authConfig(auth.ModeNone), Options{Assistant: AssistantInfo{Panel: true, Dictation: true}})
	if info := on.session(nil); info.Assistant == nil || !info.Assistant.Dictation {
		t.Errorf("with a transcription: %+v", info.Assistant)
	}
	off := newEnv(t, authConfig(auth.ModeNone), Options{Assistant: AssistantInfo{Panel: true}})
	if info := off.session(nil); info.Assistant == nil || info.Assistant.Dictation {
		t.Errorf("without: %+v", info.Assistant)
	}
}
