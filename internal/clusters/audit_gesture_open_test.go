package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/auth"
)

// Each kind of reader opens the entries of its scope; the others are answered as unknown ones, with no name of theirs.
func TestAuditGestureReaders(t *testing.T) {
	r := serveRoles(t, strings.Replace(localClusters, "  mode: local\n", "  mode: local\n  super_admins: [root]\n", 1))
	ctx := context.Background()
	r.addLocal("rita", auth.RoleReader, nil)
	r.addLocal("olga", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	r.addLocal("dana", auth.RoleOperator, map[string]auth.Role{"b": auth.RoleReader, "c": auth.RoleNone})
	r.addLocal("root", auth.RoleReader, nil)
	put := func(actor, action, target string, details any) int64 {
		t.Helper()
		if err := r.st.Audit(ctx, actor, action, target, details); err != nil {
			t.Fatal(err)
		}
		var id int64
		if err := r.st.Meta.QueryRowContext(ctx, `SELECT max(id) FROM audit`).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	onA := put("zed", "action.topic.create", "a/alpha", nil)
	onC := put("hush", "action.topic.create", "c/hidden-topic", nil)
	role := put("cli", "user.role", "bob", json.RawMessage(`{"role":"operator","clusters":{"c":"reader"},"before":{"role":"reader"}}`))
	own := put("rita", "action.topic.create", "a/mine", nil)
	door := put("zed", "platform.access_on", "chatops", nil)

	read := func(name string, id int64, query string, code int) string {
		t.Helper()
		status, body := r.must(name, localPassword).do("GET", fmt.Sprintf("/api/v1/audit/gestures/%d%s", id, query), nil)
		if status != code {
			t.Errorf("%s %d%s: %d %s", name, id, query, status, body)
		}
		if code != 200 {
			for _, n := range []string{"alpha", "hidden-topic", "hush", "bob", "zed", "chatops"} {
				if strings.Contains(body, n) {
					t.Errorf("%s reads %q: %s", name, n, body)
				}
			}
		}
		return body
	}
	read("rita", onA, "", 403)
	read("rita", onA, "?mine=1", 404)
	read("rita", own, "?mine=1", 200)
	if body := read("olga", onA, "", 200); !strings.Contains(body, `"cluster":"a"`) || !strings.Contains(body, `"target":"alpha"`) {
		t.Errorf("on a cluster: %s", body)
	}
	read("olga", onC, "", 404)
	read("olga", role, "", 404)
	read("dana", onC, "", 404)
	body := read("dana", role, "", 200)
	if !strings.Contains(body, `"of":"rights"`) || !strings.Contains(body, `{"name":"role","before":"reader","after":"operator","hit":true}`) ||
		strings.Contains(body, `"name":"c"`) {
		t.Errorf("a role given: %s", body)
	}
	read("root", onA, "", 403)
	read("root", door, "?platform=chatops", 200)
	read("root", onA, "?platform=chatops", 404)
	read("dana", 999999, "", 404)
	// A call of the MCP server has no right of super administrator.
	code, out, _ := r.server.Call(ctx, auth.User{Name: "root", Role: auth.RoleReader, Super: true}, "GET",
		fmt.Sprintf("/api/v1/audit/gestures/%d?platform=chatops", door), nil)
	if code != 403 {
		t.Errorf("super through a call: %d %s", code, out)
	}
}
