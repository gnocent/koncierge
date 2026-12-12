package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"koncierge/internal/auth"
)

// A call in process goes through the guard of the route with its caller:
// the role is checked, no cookie nor CSRF token is needed.
func TestCall(t *testing.T) {
	e := localEnv(t)
	who := func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, http.StatusCreated, map[string]string{"user": e.srv.User(r).Name})
	}
	e.srv.Handle("GET /api/v1/read", Reader, who)
	e.srv.Handle("POST /api/v1/act", Operator, who)
	ctx := context.Background()
	bob := auth.User{Name: "bob", Role: auth.RoleReader}
	alice := auth.User{Name: "alice", Role: auth.RoleOperator}

	if code, body, err := e.srv.Call(ctx, bob, "GET", "/api/v1/read", nil); err != nil || code != 201 || !strings.Contains(string(body), `"user":"bob"`) {
		t.Errorf("reader read: %d %s %v", code, body, err)
	}
	if code, _, _ := e.srv.Call(ctx, bob, "POST", "/api/v1/act", map[string]int{"x": 1}); code != 403 {
		t.Errorf("reader act: %d", code)
	}
	if code, body, _ := e.srv.Call(ctx, alice, "POST", "/api/v1/act", map[string]int{"x": 1}); code != 201 || !strings.Contains(string(body), "alice") {
		t.Errorf("operator act: %d %s", code, body)
	}
	if code, _, _ := e.srv.Call(ctx, alice, "GET", "/api/v1/nothing", nil); code != 404 {
		t.Errorf("unknown route: %d", code)
	}
	// From outside, the same routes still want a session.
	if rec := e.do(call{method: "GET", path: "/api/v1/read"}); rec.Code != 401 {
		t.Errorf("outside: %d", rec.Code)
	}
}
