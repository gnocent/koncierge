package api

import (
	"encoding/json"
	"koncierge/internal/buildinfo"
	"net/http"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/config"
)

// The answer of a session says how it was opened and where its roles come from; before a sign-in it only names the provider.
func TestSessionAnswerOfAnOIDCSignIn(t *testing.T) {
	e, srv := oidcEnv(t, "ops", "prod-read")
	e.srv.auth.SetClusters([]config.Cluster{{ID: "prod", Access: &config.Access{ReaderGroups: []string{"prod-read"}}}, {ID: "dr"}})
	host := strings.TrimPrefix(srv.URL, "http://")
	if info := e.session(nil); info.Authenticated || info.OIDCIssuer != host || info.SignedInBy != "" || info.RoleGroup != "" || info.ClusterRoles != nil || info.ExpiresMs != 0 || info.BuiltMs != 0 {
		t.Errorf("before sign-in: %+v", info)
	}
	cb, flow := e.oidcStart(t, srv)
	var session *http.Cookie
	for _, c := range e.do(call{method: "GET", path: cb, cookie: flow}).Result().Cookies() {
		if c.Name == auth.CookieName {
			session = c
		}
	}
	info := e.session(session)
	if info.OIDCIssuer != host || info.SignedInBy != "oidc" || info.RoleGroup != "ops" || len(info.ClusterRoles) != 1 ||
		info.ClusterRoles[0] != (ClusterRole{Cluster: "prod", Role: auth.RoleReader, Group: "prod-read"}) {
		t.Errorf("session: %+v", info)
	}
	if info.BuiltMs != buildinfo.BuiltMs() {
		t.Errorf("built_ms %d, want %d", info.BuiltMs, buildinfo.BuiltMs())
	}
	if want := e.clk.Now().Add(authConfig(auth.ModeOIDC).Session.Max).UnixMilli(); info.ExpiresMs != want {
		t.Errorf("expires_ms %d, want %d", info.ExpiresMs, want)
	}
}

// A local session says it is local, has no group and names no provider.
func TestSessionAnswerOfALocalLogin(t *testing.T) {
	e := localEnv(t)
	e.addLocal("alice", auth.RoleOperator)
	rec := e.do(call{method: "POST", path: "/api/v1/login", body: `{"name":"alice","password":"` + testPassword + `"}`})
	var login SessionInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &login); err != nil || rec.Code != 200 {
		t.Fatalf("login: %d %s", rec.Code, rec.Body.String())
	}
	cookie, _, _ := e.login("alice", testPassword)
	got := e.session(cookie)
	for name, info := range map[string]SessionInfo{"login": login, "session": got} {
		if info.SignedInBy != "local" || info.RoleGroup != "" || info.OIDCIssuer != "" || info.ClusterRoles != nil || info.ExpiresMs == 0 {
			t.Errorf("%s: %+v", name, info)
		}
	}
	if strings.Contains(rec.Body.String(), "role_group") || strings.Contains(rec.Body.String(), "oidc_issuer") {
		t.Errorf("fields that should be absent: %s", rec.Body.String())
	}
}
