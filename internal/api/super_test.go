package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"koncierge/internal/auth"
)

const whoami = "/api/v1/settings/whoami"

// superEnv is a local server with the MCP door open, where "root" (a reader) and "boss" (an
// operator) are named in auth.super_admins, and "op" and "rd" are plain.
func superEnv(t *testing.T) *env {
	cfg := authConfig(auth.ModeLocal)
	cfg.SuperAdmins = []string{"root", "boss"}
	e := newEnv(t, cfg, Options{Assistant: AssistantInfo{MCP: true}})
	e.srv.HandleBearer("POST /mcp", func(w http.ResponseWriter, r *http.Request) {
		u := e.srv.User(r)
		WriteJSON(w, http.StatusOK, map[string]any{"user": u.Name, "super": u.Super})
	})
	e.addLocal("root", auth.RoleReader)
	e.addLocal("boss", auth.RoleOperator)
	e.addLocal("op", auth.RoleOperator)
	e.addLocal("rd", auth.RoleReader)
	return e
}

// The Super guard lets in the session of a super administrator, by the file, and
// answers 404 to every other session, an operator included, with the very words of a path that is
// not a route; without a session it is 401, like every route.
func TestTheSuperGuardHidesTheRouteFromOthers(t *testing.T) {
	e := superEnv(t)
	absent := e.do(call{method: "GET", path: "/api/v1/settings/nothing"})
	if absent.Code != 404 {
		t.Fatalf("a path that is not a route: %d", absent.Code)
	}
	for name, want := range map[string]int{"root": 200, "boss": 200, "op": 404, "rd": 404} {
		cookie, _, status := e.login(name, testPassword)
		if status != 200 {
			t.Fatalf("login %s: %d", name, status)
		}
		rec := e.do(call{method: "GET", path: whoami, cookie: cookie})
		if rec.Code != want {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
		switch want {
		case 200:
			if !strings.Contains(rec.Body.String(), `"user":"`+name+`"`) || !strings.Contains(rec.Body.String(), `"super":true`) {
				t.Errorf("%s: %s", name, rec.Body.String())
			}
		case 404:
			if rec.Body.String() != absent.Body.String() {
				t.Errorf("%s: the refusal tells the route exists: %q against %q", name, rec.Body.String(), absent.Body.String())
			}
		}
	}
	if rec := e.do(call{method: "GET", path: whoami}); rec.Code != 401 {
		t.Errorf("no session: %d", rec.Code)
	}
}

// A state-changing route behind Super still wants the CSRF token, and the guard answers 404 before
// anything else to a caller that is not one.
func TestASuperRouteWantsTheCSRFToken(t *testing.T) {
	e := superEnv(t)
	hit := 0
	e.srv.Handle("POST /api/v1/settings/probe", Super, func(w http.ResponseWriter, r *http.Request) {
		hit++
		WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
	root, csrf, _ := e.login("root", testPassword)
	op, opCSRF, _ := e.login("op", testPassword)
	for _, tc := range []struct {
		name string
		c    call
		want int
	}{
		{"root without the token", call{method: "POST", path: "/api/v1/settings/probe", body: `{}`, cookie: root}, 403},
		{"root", call{method: "POST", path: "/api/v1/settings/probe", body: `{}`, cookie: root, csrf: csrf}, 200},
		{"operator with its token", call{method: "POST", path: "/api/v1/settings/probe", body: `{}`, cookie: op, csrf: opCSRF}, 404},
		{"operator without", call{method: "POST", path: "/api/v1/settings/probe", body: `{}`, cookie: op}, 404},
		{"root from another site", call{method: "POST", path: "/api/v1/settings/probe", body: `{}`, cookie: root, csrf: csrf,
			header: map[string]string{"Content-Type": "application/json", "Origin": "https://evil.example"}}, 403},
	} {
		if rec := e.do(tc.c); rec.Code != tc.want {
			t.Errorf("%s: %d %s", tc.name, rec.Code, rec.Body.String())
		}
	}
	if hit != 1 {
		t.Errorf("the handler ran %d times", hit)
	}
}

// The session says whether the person is a super administrator (the entry of the menu), at the
// login and after.
func TestTheSessionSaysWhetherTheCallerIsASuperAdministrator(t *testing.T) {
	e := superEnv(t)
	for name, want := range map[string]bool{"root": true, "boss": true, "op": false, "rd": false} {
		rec := e.do(call{method: "POST", path: "/api/v1/login", body: `{"name":"` + name + `","password":"` + testPassword + `"}`})
		if got := strings.Contains(rec.Body.String(), `"super":true`); got != want || !strings.Contains(rec.Body.String(), `"super":`) {
			t.Errorf("login of %s: %s", name, rec.Body.String())
		}
		cookie, _, _ := e.login(name, testPassword)
		if got := e.session(cookie).Super; got != want {
			t.Errorf("session of %s: super=%v", name, got)
		}
	}
	// Without a session it is false.
	if info := e.session(nil); info.Super || info.Authenticated {
		t.Errorf("no session: %+v", info)
	}
}

// A personal token is refused on a Super route (it is not a session), and the caller that the MCP
// door resolves from a token of a super administrator is not one.
func TestAPersonalTokenNeverReachesASuperRoute(t *testing.T) {
	e := superEnv(t)
	for _, name := range []string{"root", "boss"} {
		cookie, csrf, _ := e.login(name, testPassword)
		tc := e.createToken(cookie, csrf, "claude")
		bearer := map[string]string{"Authorization": "Bearer " + tc.Secret}
		if rec := e.do(call{method: "GET", path: whoami, header: bearer}); rec.Code != 401 {
			t.Errorf("%s, token on the route: %d %s", name, rec.Code, rec.Body.String())
		}
		// Even with the session cookie of the same person next to it, the cookie decides, not the token.
		if rec := e.do(call{method: "GET", path: whoami, header: bearer, cookie: cookie}); rec.Code != 200 {
			t.Errorf("%s, cookie and token: %d", name, rec.Code)
		}
		if code, body := e.mcp(tc.Secret); code != 200 || !strings.Contains(body, `"user":"`+name+`"`) || !strings.Contains(body, `"super":false`) {
			t.Errorf("%s, caller of the MCP door: %d %s", name, code, body)
		}
	}
}

// A call in process, which is how the assistant and the MCP server ask the API, takes the flag off
// the caller: a super administrator gets 404 on a Super route, as anybody else.
func TestACallInProcessIsNeverSuper(t *testing.T) {
	e := superEnv(t)
	ctx := context.Background()
	for _, u := range []auth.User{
		{Name: "root", Role: auth.RoleOperator, Super: true},
		{Name: "boss", Role: auth.RoleOperator, Super: true},
		{Name: "op", Role: auth.RoleOperator},
	} {
		code, body, err := e.srv.Call(ctx, u, "GET", whoami, nil)
		if err != nil || code != 404 {
			t.Errorf("%s: %d %s %v", u.Name, code, body, err)
		}
	}
	// The same route is served to the session of the same person.
	cookie, _, _ := e.login("root", testPassword)
	if rec := e.do(call{method: "GET", path: whoami, cookie: cookie}); rec.Code != 200 {
		t.Errorf("session: %d", rec.Code)
	}
	// The flag of the caller that was passed is not changed: Call works on a copy.
	u := auth.User{Name: "root", Super: true}
	e.srv.Call(ctx, u, "GET", whoami, nil)
	if !u.Super {
		t.Error("Call changed the caller of its own caller")
	}
}

// Mode none on an address that is not local has no super administrator: the route is 404 for
// everybody, and the session says no.
func TestModeNoneHasNoSettingsRoute(t *testing.T) {
	e := newEnv(t, authConfig(auth.ModeNone), Options{})
	if rec := e.do(call{method: "GET", path: whoami}); rec.Code != 404 {
		t.Errorf("mode none: %d", rec.Code)
	}
	if info := e.session(nil); info.Super || info.Role != auth.RoleOperator {
		t.Errorf("session in mode none: %+v", info)
	}
	if code, _, _ := e.srv.Call(context.Background(), auth.Anonymous(), "GET", whoami, nil); code != 404 {
		t.Errorf("call in process, mode none: %d", code)
	}
	// A server without authentication at all (tests of the other packages) is the same.
	bare := &env{t: t, srv: New(Options{})}
	if rec := bare.do(call{method: "GET", path: whoami}); rec.Code != 404 {
		t.Errorf("no authentication service: %d", rec.Code)
	}
}

// Mode none on a loopback address: the visitor is a super administrator, the route is served.
func TestModeNoneOnALocalAddressServesTheSettingsRoute(t *testing.T) {
	e := newEnv(t, authConfig(auth.ModeNone), Options{})
	e.srv.auth.SetLocalListen(true)
	if rec := e.do(call{method: "GET", path: whoami}); rec.Code != 200 {
		t.Errorf("mode none, local: %d", rec.Code)
	}
	if info := e.session(nil); !info.Super || info.Role != auth.RoleOperator {
		t.Errorf("session in mode none, local: %+v", info)
	}
	// The tools of the assistant and the MCP server never speak with the flag.
	if code, _, _ := e.srv.Call(context.Background(), auth.Anonymous(), "GET", whoami, nil); code != 404 {
		t.Errorf("call in process, mode none, local: %d", code)
	}
}

// A name taken off auth.super_admins loses the settings at the next start: the server that starts
// on the same database with the new file answers 404 to the session that was open, and says in the
// session that the person is not one. The database holds nothing that would keep the role.
func TestANameTakenOffTheFileLosesTheRouteAtTheNextStart(t *testing.T) {
	e := superEnv(t)
	cookie, _, _ := e.login("boss", testPassword)
	if rec := e.do(call{method: "GET", path: whoami, cookie: cookie}); rec.Code != 200 {
		t.Fatalf("before: %d", rec.Code)
	}
	next := authConfig(auth.ModeLocal)
	next.SuperAdmins = []string{"root"}
	restarted := &env{t: t, st: e.st, clk: e.clk, srv: New(Options{Clock: e.clk, Store: e.st, Auth: auth.New(next, e.st, e.clk, e.srv.log, false)})}
	if rec := restarted.do(call{method: "GET", path: whoami, cookie: cookie}); rec.Code != 404 {
		t.Errorf("after the restart: %d", rec.Code)
	}
	if info := restarted.session(cookie); info.Super || !info.Authenticated || info.Role != auth.RoleOperator {
		t.Errorf("session after the restart: %+v", info)
	}
	// Whoever stays in the file keeps it, on the same session.
	root, _, _ := restarted.login("root", testPassword)
	if rec := restarted.do(call{method: "GET", path: whoami, cookie: root}); rec.Code != 200 {
		t.Errorf("root after the restart: %d", rec.Code)
	}
}
