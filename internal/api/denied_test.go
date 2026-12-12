package api

import (
	"context"
	"net/http"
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

func TestDeniedStaysQuietForTheOtherCodes(t *testing.T) {
	e := localEnv(t)
	e.srv.SetClusterLookup(func(id string) bool { return id != "zzz" })
	e.srv.Handle("POST /api/v1/clusters/{id}/x", Operator, func(w http.ResponseWriter, r *http.Request) {})
	e.addWithRoles("reader", auth.RoleReader, map[string]auth.Role{"hidden": auth.RoleNone})
	cookie, csrf, _ := e.login("reader", testPassword)
	// A cluster that she does not see or that does not exist: 404, nothing written. A request without the CSRF token: nothing.
	for _, id := range []string{"hidden", "zzz"} {
		if got := e.do(call{method: "POST", path: "/api/v1/clusters/" + id + "/x", cookie: cookie, csrf: csrf}).Code; got != 404 {
			t.Errorf("%s: %d, want 404", id, got)
		}
	}
	e.do(call{method: "POST", path: "/api/v1/clusters/a/x", cookie: cookie})
	if n := len(e.denials()); n != 1 {
		// The request with no CSRF token passes the role guard first: only the role refusal is written.
		t.Errorf("%d lines, want 1", n)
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
