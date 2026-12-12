package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// addWithRoles creates a local account with a global role and roles on clusters.
func (e *env) addWithRoles(name string, role auth.Role, clusters map[string]auth.Role) {
	e.t.Helper()
	h, err := auth.HashPassword(testPassword)
	if err != nil {
		e.t.Fatal(err)
	}
	on := map[string]string{}
	for id, r := range clusters {
		on[id] = auth.RoleName(r)
	}
	if err := e.st.CreateUser(context.Background(), store.User{Name: name, Role: auth.RoleName(role), Source: auth.SourceLocal, Password: h, Clusters: on}); err != nil {
		e.t.Fatal(err)
	}
}

// The guard by role and by cluster: a route about a cluster is hidden (404, the
// answer for a cluster that does not exist) from whoever has no role on it,
// then wants the operator role there for an operator route; a route about no
// cluster wants the global role, except those that serve every cluster.
func TestGuardByCluster(t *testing.T) {
	e := localEnv(t)
	e.srv.SetClusterLookup(func(id string) bool { return id != "zzz" })
	who := func(w http.ResponseWriter, r *http.Request) {
		status := http.StatusOK
		if r.Method == http.MethodPost {
			status = http.StatusCreated
		}
		WriteJSON(w, status, map[string]string{"user": e.srv.User(r).Name})
	}
	e.srv.Handle("GET /api/v1/clusters/{id}/topics", Reader, who)
	e.srv.Handle("POST /api/v1/clusters/{id}/topics", Operator, who)
	e.srv.Handle("POST /api/v1/global", Operator, who)
	e.srv.Handle("POST /api/v1/anywhere", OperatorAnywhere, who)

	e.addWithRoles("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator, "b": auth.RoleReader, "c": auth.RoleNone})
	e.addWithRoles("bob", auth.RoleReader, map[string]auth.Role{"c": auth.RoleNone})
	e.addWithRoles("carol", auth.RoleOperator, map[string]auth.Role{"b": auth.RoleReader})
	// dave has a role when he logs in (an account without one is refused, T9.18)
	// and loses it while his session is open: the guard then hides all.
	e.addWithRoles("dave", auth.RoleReader, nil)
	e.addLocal("erin", auth.RoleReader)

	type visit struct{ method, path string }
	read := func(c string) visit { return visit{"GET", "/api/v1/clusters/" + c + "/topics"} }
	act := func(c string) visit { return visit{"POST", "/api/v1/clusters/" + c + "/topics"} }
	names := []string{"alice", "bob", "carol", "dave", "erin"}
	type session struct {
		cookie *http.Cookie
		csrf   string
	}
	sessions := map[string]session{}
	for _, name := range names {
		cookie, csrf, status := e.login(name, testPassword)
		if status != 200 {
			t.Fatalf("login %s: %d", name, status)
		}
		sessions[name] = session{cookie, csrf}
	}
	if err := e.st.UpdateUserRoles(context.Background(), "dave", auth.RoleName(auth.RoleNone), nil); err != nil {
		t.Fatal(err)
	}
	// The answers of alice, bob, carol, dave and erin, in this order.
	for v, want := range map[visit][5]int{
		read("a"):                    {200, 200, 200, 404, 200},
		read("b"):                    {200, 200, 200, 404, 200},
		read("c"):                    {404, 404, 200, 404, 200},
		read("zzz"):                  {404, 404, 404, 404, 404},
		act("a"):                     {201, 403, 201, 404, 403},
		act("b"):                     {403, 403, 403, 404, 403},
		act("c"):                     {404, 404, 201, 404, 403},
		act("zzz"):                   {404, 404, 404, 404, 404},
		{"POST", "/api/v1/global"}:   {403, 403, 201, 403, 403},
		{"POST", "/api/v1/anywhere"}: {201, 403, 201, 403, 403},
		{"GET", "/api/v1/audit"}:     {200, 403, 200, 403, 403},
		{"GET", "/api/v1/me/prefs"}:  {200, 200, 200, 200, 200},
	} {
		for i, name := range names {
			body := ""
			if v.method == "POST" {
				body = "{}"
			}
			if rec := e.do(call{method: v.method, path: v.path, body: body, cookie: sessions[name].cookie, csrf: sessions[name].csrf}); rec.Code != want[i] {
				t.Errorf("%s %s %s: %d %s, want %d", name, v.method, v.path, rec.Code, rec.Body.String(), want[i])
			}
		}
	}
	// A hidden cluster is told as one that does not exist, to the word.
	cookie, csrf := sessions["alice"].cookie, sessions["alice"].csrf
	hidden := e.do(call{method: "POST", path: "/api/v1/clusters/c/topics", body: "{}", cookie: cookie, csrf: csrf})
	missing := e.do(call{method: "POST", path: "/api/v1/clusters/zzz/topics", body: "{}", cookie: cookie, csrf: csrf})
	hiddenRead := e.do(call{method: "GET", path: "/api/v1/clusters/c/topics", cookie: cookie})
	if hidden.Body.String() != missing.Body.String() || hiddenRead.Body.String() != missing.Body.String() || !strings.Contains(missing.Body.String(), `"not_found"`) {
		t.Errorf("hidden %q, read %q, missing %q", hidden.Body.String(), hiddenRead.Body.String(), missing.Body.String())
	}
	// The session says the global role, and nothing when there is none.
	if info := e.session(cookie); info.Role != auth.RoleNone || !info.Authenticated {
		t.Errorf("session of alice: %+v", info)
	}
	bobCookie := sessions["bob"].cookie
	if info := e.session(bobCookie); info.Role != auth.RoleReader {
		t.Errorf("session of bob: %+v", info)
	}
}

// A call in process comes with the roles of its caller, and goes through the same guard.
func TestCallByCluster(t *testing.T) {
	e := localEnv(t)
	e.srv.SetClusterLookup(func(id string) bool { return id != "zzz" })
	who := func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, http.StatusOK, map[string]string{"ok": "yes"})
	}
	e.srv.Handle("GET /api/v1/clusters/{id}/topics", Reader, who)
	e.srv.Handle("POST /api/v1/clusters/{id}/topics", Operator, who)
	alice := auth.User{Name: "alice", Clusters: map[string]auth.Role{"a": auth.RoleOperator, "b": auth.RoleReader, "c": auth.RoleNone}}
	ctx := context.Background()
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{"GET", "/api/v1/clusters/a/topics", 200}, {"GET", "/api/v1/clusters/b/topics", 200}, {"GET", "/api/v1/clusters/c/topics", 404},
		{"POST", "/api/v1/clusters/a/topics", 200}, {"POST", "/api/v1/clusters/b/topics", 403}, {"POST", "/api/v1/clusters/c/topics", 404},
		{"GET", "/api/v1/clusters/d/topics", 404}, // the global role: none
	} {
		if code, _, _ := e.srv.Call(ctx, alice, tc.method, tc.path, map[string]int{}); code != tc.want {
			t.Errorf("%s %s: %d, want %d", tc.method, tc.path, code, tc.want)
		}
	}
}

// The journal: a global operator reads it all but the clusters where it is less;
// someone who operates some clusters reads those; the entries without a cluster
// are for the first.
func TestAuditByCluster(t *testing.T) {
	e := localEnv(t)
	e.srv.SetClusterLookup(func(id string) bool { return id != "zzz" })
	ctx := context.Background()
	for _, target := range []string{"a/t", "b/t", "c/t", "", "10.0.0.1"} {
		e.st.Audit(ctx, "x", "act", target, nil)
	}
	e.addWithRoles("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator, "b": auth.RoleReader})
	e.addWithRoles("bob", auth.RoleReader, map[string]auth.Role{"b": auth.RoleOperator})
	e.addWithRoles("carol", auth.RoleOperator, map[string]auth.Role{"b": auth.RoleReader})
	e.addLocal("dave", auth.RoleOperator)
	sessions := map[string]*http.Cookie{}
	for _, name := range []string{"alice", "bob", "carol", "dave"} {
		sessions[name], _, _ = e.login(name, testPassword)
	}
	// targets gives the status and the targets of the entries that the test wrote.
	targets := func(name, query string) (int, []string) {
		t.Helper()
		rec := e.do(call{method: "GET", path: "/api/v1/audit" + query, cookie: sessions[name]})
		var entries []store.AuditEntry
		json.Unmarshal(rec.Body.Bytes(), &entries)
		var out []string
		for _, en := range entries {
			if en.Action == "act" {
				out = append(out, en.Target)
			}
		}
		slices.Sort(out)
		return rec.Code, out
	}
	for name, tc := range map[string]struct {
		who, query string
		status     int
		want       []string
	}{
		"operator of one cluster":              {"alice", "", 200, []string{"a/t"}},
		"operator of another":                  {"bob", "", 200, []string{"b/t"}},
		"global operator, a cluster as reader": {"carol", "", 200, []string{"", "10.0.0.1", "a/t", "c/t"}},
		"global operator":                      {"dave", "", 200, []string{"", "10.0.0.1", "a/t", "b/t", "c/t"}},
		"the cluster asked":                    {"dave", "?cluster=c", 200, []string{"c/t"}},
		"a cluster she does not operate":       {"alice", "?cluster=b", 403, nil},
		"a cluster she does not see":           {"alice", "?cluster=c", 404, nil},
		"a cluster that does not exist":        {"dave", "?cluster=zzz", 404, nil},
		"a cluster of which carol is reader":   {"carol", "?cluster=b", 403, nil},
	} {
		if status, got := targets(tc.who, tc.query); status != tc.status || !slices.Equal(got, tc.want) {
			t.Errorf("%s: %d %q, want %d %q", name, status, got, tc.status, tc.want)
		}
	}
}
