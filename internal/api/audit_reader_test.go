package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// Each kind of reader gets the lines, the totals and the names of its scope, on the journal and on its summary alike.
func TestAuditReader(t *testing.T) {
	cfg := authConfig(auth.ModeLocal)
	cfg.SuperAdmins = []string{"root"}
	e := newEnv(t, cfg, Options{})
	ctx := context.Background()
	e.addWithRoles("rita", auth.RoleReader, nil)
	e.addWithRoles("olga", auth.RoleNone, map[string]auth.Role{"north": auth.RoleOperator})
	e.addWithRoles("dana", auth.RoleOperator, map[string]auth.Role{"south": auth.RoleReader, "secret": auth.RoleNone})
	e.addWithRoles("root", auth.RoleReader, nil)
	for _, c := range []string{"north", "south", "secret"} {
		e.st.Audit(ctx, "zed", "action.topic.create", c+"/a", map[string]any{"state": "done"})
	}
	e.st.Audit(ctx, "cli", "user.role", "bob", map[string]any{
		"clusters": map[string]string{"north": "operator", "secret": "operator"},
		"before":   map[string]any{"role": "reader", "clusters": map[string]string{"secret": "reader", "south": "reader"}},
	})
	e.st.Audit(ctx, "zed", "alert.message", "", map[string]any{"clusters": []string{"north"}, "subject": "seen"})
	e.st.Audit(ctx, "hush", "alert.message", "", map[string]any{"clusters": []string{"north", "secret"}, "subject": "hidden-one"})
	e.st.Audit(ctx, "hush", "alert.message_export", "", map[string]any{"subject": "hidden-free"})

	e.st.Audit(ctx, "cli", "platform.access_on", "chatops", nil)

	// read gives the lines and the total of the summary, and both bodies.
	read := func(name string, listCode int, query string) (lines []store.AuditEntry, total int, bodies string) {
		t.Helper()
		cookie, _, _ := e.login(name, testPassword)
		list := e.do(call{method: "GET", path: "/api/v1/audit" + query, cookie: cookie})
		sum := e.do(call{method: "GET", path: "/api/v1/audit/summary" + query, cookie: cookie})
		if list.Code != listCode || sum.Code != listCode {
			t.Fatalf("%s: %d %d", name, list.Code, sum.Code)
		}
		if listCode != 200 {
			return nil, 0, list.Body.String() + sum.Body.String()
		}
		var out struct{ Total int }
		if err := json.Unmarshal(list.Body.Bytes(), &lines); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(sum.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return lines, out.Total, list.Body.String() + sum.Body.String()
	}
	absent := func(who, body string, names ...string) {
		t.Helper()
		for _, n := range names {
			if strings.Contains(body, n) {
				t.Errorf("%s reads %q", who, n)
			}
		}
	}
	targets := func(lines []store.AuditEntry) string {
		var out []string
		for _, l := range lines {
			if l.Action == "action.topic.create" {
				out = append(out, l.Target)
			}
		}
		return strings.Join(out, " ")
	}

	_, _, body := read("rita", 403, "")
	absent("a reader", body, "secret", "zed", "hush")

	lines, total, body := read("olga", 200, "")
	if targets(lines) != "north/a" || len(lines) != 1 || total != 1 {
		t.Errorf("an operator of one cluster: %d lines, %d counted, %q", len(lines), total, targets(lines))
	}
	absent("an operator of one cluster", body, "secret", "south", "hush", "bob")

	lines, total, body = read("dana", 200, "")
	if targets(lines) != "north/a" || total != len(lines) {
		t.Errorf("an operator by default: %d lines, %d counted, %q", len(lines), total, targets(lines))
	}
	absent("an operator by default", body, "secret", "south/a", "hush", "hidden-")
	if !strings.Contains(body, `"seen"`) || !strings.Contains(body, `"before":{"clusters":{"south":"reader"}`) {
		t.Errorf("an operator by default loses what it may read: %s", body)
	}

	// A super administrator who operates nothing comes in by the door of one access, and no other way.
	_, _, body = read("root", 403, "")
	absent("a super administrator who operates nothing", body, "zed", "hush")
	lines, total, body = read("root", 200, "?platform=chatops")
	if len(lines) != 1 || lines[0].Target != "chatops" || total != 1 {
		t.Errorf("the door of one access: %d lines, %d counted, %s", len(lines), total, body)
	}

	// A tool of a super administrator: the flag is taken off, and the messages of others stay hidden.
	me := auth.User{Name: "dana", Role: auth.RoleOperator, Super: true, Clusters: map[string]auth.Role{"secret": auth.RoleNone}}
	for _, path := range []string{"/api/v1/audit", "/api/v1/audit/summary", "/api/v1/audit/mine"} {
		code, out, err := e.srv.Call(ctx, me, "GET", path, nil)
		if err != nil || code != 200 {
			t.Fatalf("%s: %d %v", path, code, err)
		}
		absent("a tool "+path, string(out), "secret", "hush", "hidden-")
	}
}

func TestAuditReaderSees(t *testing.T) {
	op := auth.User{Name: "o", Role: auth.RoleNone, Clusters: map[string]auth.Role{"north": auth.RoleOperator, "south": auth.RoleReader}}
	for who, c := range map[string]struct {
		rd   AuditReader
		want map[string]bool
	}{
		"journal": {AuditReader{me: op, scope: auditScope(op)}, map[string]bool{"north": true, "south": false, "": false}},
		"mine":    {AuditReader{me: op, mine: true}, map[string]bool{"north": true, "south": true, "other": false, "": true}},
	} {
		for cluster, want := range c.want {
			if got := c.rd.Sees(cluster); got != want {
				t.Errorf("%s %q: %v", who, cluster, got)
			}
		}
	}
}

// auditBody reads a route of the journal as one account.
func (e *env) auditBody(name, path string) string {
	e.t.Helper()
	cookie, _, _ := e.login(name, testPassword)
	rec := e.do(call{method: "GET", path: path, cookie: cookie})
	if rec.Code != 200 {
		e.t.Fatalf("%s %s: %d %s", name, path, rec.Code, rec.Body)
	}
	return rec.Body.String()
}

// The lines written with the bare name of a cluster as their target name it: they follow the scope like the others.
func TestAuditReaderBareClusterTarget(t *testing.T) {
	e := newEnv(t, authConfig(auth.ModeLocal), Options{})
	e.addWithRoles("dana", auth.RoleOperator, map[string]auth.Role{"secret": auth.RoleNone})
	e.st.Audit(context.Background(), "zed", "koncierge.rights.refresh", "secret", nil)
	e.st.Audit(context.Background(), "dana", "koncierge.rights.refresh", "secret", nil)
	for _, path := range []string{"/api/v1/audit", "/api/v1/audit/summary", "/api/v1/audit/mine", "/api/v1/audit?q=rights"} {
		if body := e.auditBody("dana", path); strings.Contains(body, "secret") || strings.Contains(body, "rights.refresh") {
			t.Errorf("%s: %s", path, body)
		}
	}
}

// A search must not find an entry by a name that is then taken out of it.
func TestAuditReaderSearchOnCleanedEntry(t *testing.T) {
	e := newEnv(t, authConfig(auth.ModeLocal), Options{})
	e.addWithRoles("dana", auth.RoleOperator, map[string]auth.Role{"secret": auth.RoleNone})
	ctx := context.Background()
	e.st.Audit(ctx, "cli", "user.role", "older", map[string]any{"note": "secret"})
	e.st.Audit(ctx, "dana", "user.role", "bob", map[string]any{"clusters": map[string]string{"secret": "operator"}})
	for _, path := range []string{"/api/v1/audit?limit=1&q=SECRET", "/api/v1/audit/mine?q=secret"} {
		if body := e.auditBody("dana", path); strings.Contains(body, `"bob"`) {
			t.Errorf("%s finds it: %s", path, body)
		}
	}
	// The page goes on past what is dropped, and the other words still find the entry.
	if body := e.auditBody("dana", "/api/v1/audit?limit=1&q=secret"); !strings.Contains(body, `"older"`) {
		t.Errorf("a short page: %s", body)
	}
	if body := e.auditBody("dana", "/api/v1/audit?q=bob"); !strings.Contains(body, `"bob"`) {
		t.Errorf("lost: %s", body)
	}
}

// The date of the oldest entry is that of a line that the reader may read.
func TestAuditReaderOldestSkipsHiddenMessages(t *testing.T) {
	e := newEnv(t, authConfig(auth.ModeLocal), Options{})
	e.addWithRoles("dana", auth.RoleOperator, map[string]auth.Role{"secret": auth.RoleNone})
	ctx := context.Background()
	e.st.Audit(ctx, "hush", "alert.message", "", map[string]any{"clusters": []string{"secret"}})
	e.clk.Advance(time.Hour)
	e.st.Audit(ctx, "zed", "alert.message", "", map[string]any{"clusters": []string{"north"}})
	seen := e.clk.Now().UnixMilli()
	e.clk.Advance(time.Hour)
	var out struct {
		Retention struct{ Gestures struct{ Oldest int64 } }
	}
	if err := json.Unmarshal([]byte(e.auditBody("dana", "/api/v1/audit/summary")), &out); err != nil {
		t.Fatal(err)
	}
	if out.Retention.Gestures.Oldest != seen {
		t.Errorf("oldest %d, want %d", out.Retention.Gestures.Oldest, seen)
	}
}

// A hidden message takes no place in a page: a page is full as long as the journal goes on.
func TestAuditReaderFullPage(t *testing.T) {
	e := newEnv(t, authConfig(auth.ModeLocal), Options{})
	e.addWithRoles("dana", auth.RoleOperator, map[string]auth.Role{"secret": auth.RoleNone})
	ctx := context.Background()
	for _, c := range []string{"north/a", "north/b", "north/c"} {
		e.st.Audit(ctx, "zed", "action.topic.create", c, nil)
	}
	e.st.Audit(ctx, "hush", "alert.message", "", map[string]any{"clusters": []string{"secret"}})
	var lines []store.AuditEntry
	if err := json.Unmarshal([]byte(e.auditBody("dana", "/api/v1/audit?limit=3")), &lines); err != nil {
		t.Fatal(err)
	}
	if len(lines) != 3 {
		t.Errorf("%d lines", len(lines))
	}
}
