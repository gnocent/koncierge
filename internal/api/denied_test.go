package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// denials reads the lines auth.denied of the journal, the oldest first.
func (e *env) denials() []store.AuditEntry {
	e.t.Helper()
	all, err := e.st.Audits(context.Background(), 100, 0)
	if err != nil {
		e.t.Fatal(err)
	}
	var out []store.AuditEntry
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].Action == "auth.denied" {
			out = append(out, all[i])
		}
	}
	return out
}

func TestDeniedWritesOneLinePerPersonRouteAndCluster(t *testing.T) {
	e := localEnv(t)
	e.srv.SetClusterLookup(func(id string) bool { return true })
	ok := func(w http.ResponseWriter, r *http.Request) { WriteJSON(w, 200, map[string]string{}) }
	e.srv.Handle("POST /api/v1/clusters/{id}/actions/execute", Operator, ok)
	e.srv.Handle("POST /api/v1/clusters/{id}/other", Operator, ok)
	e.addWithRoles("reader", auth.RoleReader, nil)
	e.addWithRoles("other", auth.RoleReader, nil)
	post := func(who, cluster, route string) int {
		cookie, csrf, _ := e.login(who, testPassword)
		return e.do(call{method: "POST", path: "/api/v1/clusters/" + cluster + "/" + route, cookie: cookie, csrf: csrf}).Code
	}
	for i := 0; i < 5; i++ {
		if got := post("reader", "a", "actions/execute"); got != 403 {
			t.Fatalf("answer %d, want 403 (unchanged)", got)
		}
		e.clk.Advance(10 * time.Second)
	}
	lines := e.denials()
	if len(lines) != 1 {
		t.Fatalf("5 refusals in 1 minute: %d lines, want 1", len(lines))
	}
	l := lines[0]
	d := detailsOf(t, l)
	if l.Actor != "reader" || l.Target != "a/" || d["route"] != "POST /api/v1/clusters/{id}/actions/execute" || d["need"] != "operator" || d["have"] != "reader" || d["more"] != nil {
		t.Errorf("line: %+v", l)
	}
	// Another route, another cluster and another person each have their line.
	post("reader", "a", "other")
	post("reader", "b", "actions/execute")
	post("other", "a", "actions/execute")
	if n := len(e.denials()); n != 4 {
		t.Errorf("after three more keys: %d lines, want 4", n)
	}
	// After ten minutes the line says what was kept quiet.
	e.clk.Advance(11 * time.Minute)
	post("reader", "a", "actions/execute")
	lines = e.denials()
	last := detailsOf(t, lines[len(lines)-1])
	if len(lines) != 5 || last["more"] != float64(4) {
		t.Errorf("after 10 minutes: %d lines, more=%v, want 5 and 4", len(lines), last["more"])
	}
}

func TestDeniedStaysQuietForTheHiddenClusters(t *testing.T) {
	e := localEnv(t)
	e.srv.SetClusterLookup(func(id string) bool { return id != "zzz" })
	e.srv.Handle("POST /api/v1/clusters/{id}/x", Operator, func(w http.ResponseWriter, r *http.Request) {})
	e.addWithRoles("reader", auth.RoleReader, map[string]auth.Role{"hidden": auth.RoleNone})
	cookie, csrf, _ := e.login("reader", testPassword)
	// A cluster that she does not see or that does not exist: 404, nothing written.
	for _, id := range []string{"hidden", "zzz"} {
		if got := e.do(call{method: "POST", path: "/api/v1/clusters/" + id + "/x", cookie: cookie, csrf: csrf}).Code; got != 404 {
			t.Errorf("%s: %d, want 404", id, got)
		}
	}
	if n := len(e.denials()); n != 0 {
		t.Errorf("%d lines, want 0", n)
	}
}

// A request that misses both the role and the CSRF token is refused for the role: one line only.
func TestDeniedWritesOneLineForRoleAndCSRFMissing(t *testing.T) {
	e := localEnv(t)
	e.srv.SetClusterLookup(func(id string) bool { return true })
	e.srv.Handle("POST /api/v1/clusters/{id}/x", Operator, func(w http.ResponseWriter, r *http.Request) {})
	e.addWithRoles("reader", auth.RoleReader, nil)
	cookie, _, _ := e.login("reader", testPassword)
	if got := e.do(call{method: "POST", path: "/api/v1/clusters/a/x", cookie: cookie}).Code; got != 403 {
		t.Fatalf("status %d, want 403", got)
	}
	lines := e.denials()
	if len(lines) != 1 || detailsOf(t, lines[0])["need"] != "operator" {
		t.Errorf("lines %+v, want the one of the role", lines)
	}
}

// A request from another origin on a route of the UI is traced, anonymous.
func TestDeniedWritesTheCrossSiteOfTheUI(t *testing.T) {
	e := localEnv(t)
	e.srv.Handle("POST /api/v1/x", Reader, func(w http.ResponseWriter, r *http.Request) {})
	c := call{method: "POST", path: "/api/v1/x", header: map[string]string{"Content-Type": "application/json", "Origin": "https://attacker.example"}}
	for i := 0; i < 2; i++ {
		if got := e.do(c).Code; got != 403 {
			t.Fatalf("status %d, want 403", got)
		}
	}
	lines := e.denials()
	if len(lines) != 1 || lines[0].Actor != "anonymous" || detailsOf(t, lines[0])["reason"] != "cross_site" {
		t.Errorf("lines %+v, want one cross_site of anonymous", lines)
	}
}

// A login from a page of another site is refused and traced, as the other routes.
func TestDeniedWritesTheCrossSiteOfTheLogin(t *testing.T) {
	e := localEnv(t)
	c := call{method: "POST", path: "/api/v1/login", header: map[string]string{"Content-Type": "application/json", "Origin": "https://attacker.example"}}
	for i := 0; i < 2; i++ {
		if got := e.do(c).Code; got != 403 {
			t.Fatalf("status %d, want 403", got)
		}
	}
	lines := e.denials()
	if len(lines) != 1 || lines[0].Actor != "anonymous" || detailsOf(t, lines[0])["reason"] != "cross_site" || detailsOf(t, lines[0])["route"] != "POST /api/v1/login" {
		t.Errorf("lines %+v, want one cross_site of anonymous on the login", lines)
	}
}

func TestDeniedWritesTheMissingCSRF(t *testing.T) {
	e := localEnv(t)
	e.srv.SetClusterLookup(func(id string) bool { return true })
	e.srv.Handle("POST /api/v1/clusters/{id}/x", Operator, func(w http.ResponseWriter, r *http.Request) {})
	e.addLocal("op", auth.RoleOperator)
	cookie, _, _ := e.login("op", testPassword)
	if got := e.do(call{method: "POST", path: "/api/v1/clusters/a/x", cookie: cookie}).Code; got != 403 {
		t.Fatalf("status %d, want 403", got)
	}
	lines := e.denials()
	if len(lines) != 1 || lines[0].Actor != "op" || detailsOf(t, lines[0])["reason"] != "csrf" {
		t.Errorf("lines %+v, want one csrf of op", lines)
	}
}

func TestDeniedWithoutSessionIsWrittenOnce(t *testing.T) {
	e := localEnv(t)
	e.srv.Handle("GET /api/v1/clusters/{id}/x", Reader, func(w http.ResponseWriter, r *http.Request) {})
	for i := 0; i < 2; i++ {
		if got := e.do(call{method: "GET", path: "/api/v1/clusters/a/x"}).Code; got != 401 {
			t.Fatalf("status %d, want 401", got)
		}
	}
	lines := e.denials()
	if len(lines) != 1 || detailsOf(t, lines[0])["reason"] != "unauthenticated" {
		t.Errorf("lines %+v, want one unauthenticated", lines)
	}
	e.clk.Advance(11 * time.Minute)
	e.do(call{method: "GET", path: "/api/v1/clusters/a/x"})
	if n := len(e.denials()); n != 2 {
		t.Errorf("after 11 minutes: %d lines, want 2", n)
	}
}

func TestDeniedOfTheAssistantIsMarked(t *testing.T) {
	e := localEnv(t)
	e.srv.SetClusterLookup(func(id string) bool { return true })
	e.srv.Handle("POST /api/v1/clusters/{id}/x", Operator, func(w http.ResponseWriter, r *http.Request) {})
	u := auth.User{Name: "reader", Role: auth.RoleReader}
	if status, _, _ := e.srv.Call(context.Background(), u, "POST", "/api/v1/clusters/a/x", nil); status != 403 {
		t.Fatalf("status %d", status)
	}
	lines := e.denials()
	d := detailsOf(t, lines[0])
	if len(lines) != 1 || d["via"] != "assistant" {
		t.Errorf("lines %+v", lines)
	}
}

// anonymousRefusal files a refusal with a reason for a request that has no person, from the address.
func (e *env) anonymousRefusal(addr, reason string) {
	r := httptest.NewRequest("GET", "/api/v1/x", nil)
	r.RemoteAddr = addr + ":4321"
	e.srv.DeniedWhy(r, reason)
}

func TestDeniedAnonymousIsCappedPerHour(t *testing.T) {
	e := localEnv(t)
	for i := 0; i < 1000; i++ {
		e.anonymousRefusal(fmt.Sprintf("10.1.%d.%d", i/250, i%250+1), "unauthenticated")
	}
	lines := e.denials()
	if len(lines) != 60 {
		t.Fatalf("%d lines, want 60", len(lines))
	}
	d := detailsOf(t, lines[0])
	if lines[0].Actor != "anonymous" || d["reason"] != "unauthenticated" || d["ip"] != "10.1.0.1" || d["unwritten"] != nil {
		t.Errorf("line %+v %v", lines[0], d)
	}
	e.clk.Advance(61 * time.Minute)
	e.anonymousRefusal("10.2.0.1", "unauthenticated")
	lines = e.denials()
	last := detailsOf(t, lines[len(lines)-1])
	if len(lines) != 61 || last["unwritten"] != float64(940) {
		t.Errorf("%d lines, unwritten=%v, want 61 and 940", len(lines), last["unwritten"])
	}
}

// The count of the refusals not written is kept until a line says it, also when a window ends on a refusal that is
// not written.
func TestDeniedAnonymousUnwrittenIsKeptUntilALineSaysIt(t *testing.T) {
	var d deniedLog
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	key := func(i int) deniedKey { return deniedKey{"", "", fmt.Sprintf("10.0.0.%d", i), "csrf"} }
	d.nextAnonymous(key(1000), t0) // the window starts
	for i := 0; i < anonymousCap-1; i++ {
		d.nextAnonymous(key(i), t0.Add(55*time.Minute))
	}
	for i := 100; i < 103; i++ {
		if w, _, _ := d.nextAnonymous(key(i), t0.Add(56*time.Minute)); w {
			t.Fatal("written over the cap")
		}
	}
	// The next window starts on a refusal of an address written 6 minutes before: not written, and the count stays.
	if w, _, _ := d.nextAnonymous(key(1), t0.Add(61*time.Minute)); w {
		t.Fatal("written within the ten minutes")
	}
	if w, _, un := d.nextAnonymous(key(200), t0.Add(62*time.Minute)); !w || un != 3 {
		t.Errorf("written=%v unwritten=%d, want true and 3", w, un)
	}
	if _, _, un := d.nextAnonymous(key(201), t0.Add(63*time.Minute)); un != 0 {
		t.Errorf("unwritten=%d, said twice", un)
	}
}

// An address that sweeps routes writes one line per reason.
func TestDeniedAnonymousSweepOfRoutesWritesOneLine(t *testing.T) {
	e := localEnv(t)
	for i := 0; i < 20; i++ {
		r := httptest.NewRequest("GET", fmt.Sprintf("/api/v1/r%d", i), nil)
		r.RemoteAddr = "10.7.0.1:1"
		e.srv.DeniedWhy(r, "unauthenticated")
	}
	if n := len(e.denials()); n != 1 {
		t.Fatalf("20 routes from one address: %d lines, want 1", n)
	}
}

func TestDeniedAnonymousOnePerAddressAndReasonEveryTenMinutes(t *testing.T) {
	e := localEnv(t)
	for i := 0; i < 5; i++ {
		e.anonymousRefusal("10.1.0.1", "csrf")
		e.clk.Advance(time.Minute)
	}
	e.anonymousRefusal("10.1.0.1", "throttled")
	e.anonymousRefusal("10.1.0.2", "csrf")
	if n := len(e.denials()); n != 3 {
		t.Fatalf("%d lines, want 3", n)
	}
	e.clk.Advance(10 * time.Minute)
	e.anonymousRefusal("10.1.0.1", "csrf")
	lines := e.denials()
	if d := detailsOf(t, lines[len(lines)-1]); len(lines) != 4 || d["more"] != float64(4) {
		t.Errorf("%d lines, more=%v, want 4 and 4", len(lines), d["more"])
	}
}

func TestDeniedWhyOfAKnownPersonFollowsTheRhythmOf403(t *testing.T) {
	e := localEnv(t)
	u := auth.User{Name: "reader", Role: auth.RoleReader}
	for i := 0; i < 3; i++ {
		r := httptest.NewRequest("POST", "/api/v1/x", nil)
		r = r.WithContext(context.WithValue(r.Context(), userKey{}, u))
		e.srv.DeniedWhy(r, "csrf")
		e.clk.Advance(time.Minute)
	}
	lines := e.denials()
	if len(lines) != 1 || lines[0].Actor != "reader" || detailsOf(t, lines[0])["reason"] != "csrf" {
		t.Errorf("lines %+v", lines)
	}
}

func TestDeniedWhenLoginIsThrottled(t *testing.T) {
	e := localEnv(t)
	e.addLocal("alice", auth.RoleOperator)
	for i := 0; i < 5; i++ {
		e.login("alice", "wrong-password!")
	}
	if rec := e.do(call{method: "POST", path: "/api/v1/login", body: `{"name":"alice","password":"` + testPassword + `"}`}); rec.Code != 429 {
		t.Fatalf("status %d, want 429", rec.Code)
	}
	lines := e.denials()
	if len(lines) != 1 || detailsOf(t, lines[0])["reason"] != "throttled" {
		t.Errorf("lines %+v, want one throttled", lines)
	}
}
