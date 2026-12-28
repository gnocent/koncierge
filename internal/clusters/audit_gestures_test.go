package clusters

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/auth"
)

func gestureKeys(a *gestureRowsAnswer) (out []string) {
	for _, r := range a.Rows {
		out = append(out, r.Kind+":"+r.Key)
	}
	slices.Sort(out)
	return out
}

// Over every cluster, the rows line up by cluster, and what no account made is on one line.
func TestGestureRowsOfEveryCluster(t *testing.T) {
	r := serveRoles(t, localClusters)
	ctx := context.Background()
	for _, e := range []struct{ actor, action, target string }{
		{"carol", "action.topic.config", "a/orders"},
		{"carol", "koncierge.rights.refresh", "b"},
		{"Carol", "login.failure", "10.0.0.1"},
		{"hunter2", "login.failure", "10.0.0.1"},
		{"anonymous", "auth.denied", "a/orders"},
	} {
		if err := r.st.Audit(ctx, e.actor, e.action, e.target, nil); err != nil {
			t.Fatal(err)
		}
	}
	h := &handlers{s: r.server, reg: r.reg}
	now := r.clk.Now().UnixMilli()
	q := gestureRowsQuery{show: api.ShowAll, rows: 12, cols: 60, from: now - 3600_000, to: now + 1, accounts: map[string]string{"carol": "carol"}}
	get := func() *gestureRowsAnswer {
		a, err := h.gestureRows(ctx, api.AuditReader{}, q)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	a := get()
	if got := gestureKeys(a); !slices.Equal(got, []string{"nobody:", "person:carol"}) || a.People != 1 || a.Total != 5 {
		t.Errorf("by actor: %v, %d people, %d", got, a.People, a.Total)
	}
	q.byCluster = true
	a = get()
	if got := gestureKeys(a); !slices.Equal(got, []string{":", ":a", ":b"}) || a.People != 1 {
		t.Errorf("by cluster: %v, %d people", got, a.People)
	}
	for _, row := range a.Rows {
		for _, it := range row.Items {
			if it.Cluster != row.Key {
				t.Errorf("row %q holds %+v", row.Key, it)
			}
		}
	}
}

// Each kind of reader gets the lines and the totals of its scope from both routes, and no name of what it does not see.
func TestAuditGesturesReaders(t *testing.T) {
	r := serveRoles(t, strings.Replace(localClusters, "  mode: local\n", "  mode: local\n  super_admins: [root]\n", 1))
	ctx := context.Background()
	r.addLocal("rita", auth.RoleReader, nil)
	r.addLocal("olga", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	r.addLocal("dana", auth.RoleOperator, map[string]auth.Role{"b": auth.RoleReader, "c": auth.RoleNone})
	r.addLocal("root", auth.RoleReader, nil)
	for _, e := range []struct{ actor, action, target string }{
		{"zed", "action.topic.create", "a/alpha"},
		{"zed", "action.topic.create", "b/bravo"},
		{"hush", "action.topic.create", "c/hidden-topic"},
		{"zed", "platform.access_on", "chatops"},
	} {
		if err := r.st.Audit(ctx, e.actor, e.action, e.target, nil); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name, query string, code int) (auditGesturesAnswer, string) {
		t.Helper()
		status, body := r.must(name, localPassword).do("GET", "/api/v1/audit/gestures"+query, nil)
		if status != code {
			t.Fatalf("%s%s: %d %s", name, query, status, body)
		}
		a := auditGesturesAnswer{gestureRowsAnswer: &gestureRowsAnswer{}}
		if code == 200 {
			if err := json.Unmarshal([]byte(body), &a); err != nil {
				t.Fatal(err)
			}
		}
		return a, body
	}
	absent := func(who, body string, names ...string) {
		t.Helper()
		for _, n := range names {
			if strings.Contains(body, n) {
				t.Errorf("%s reads %q: %s", who, n, body)
			}
		}
	}
	_, body := read("rita", "?by=cluster", 403)
	absent("a reader", body, "alpha", "zed", "hush")
	_, body = read("rita", "/mine", 200)
	absent("a reader", body, "alpha", "zed", "hush")

	a, body := read("olga", "?by=cluster", 200)
	if a.Scope != auditScopeClusters || !slices.Equal(gestureKeys(a.gestureRowsAnswer), []string{":a"}) || a.Total != 1 {
		t.Errorf("operator of a: %s", body)
	}
	absent("operator of a", body, "bravo", "hidden-topic", "hush", "chatops")
	read("olga", "?cluster=c", 404)
	read("olga", "/mine?cluster=a", 200)
	read("olga", "/mine?cluster=c", 404)
	read("dana", "/mine?cluster=c", 404)

	a, body = read("dana", "?by=object", 200)
	if a.Scope != auditScopePart {
		t.Errorf("scope of dana: %s", a.Scope)
	}
	absent("operator by default", body, "hidden-topic", "hush", "bravo")

	_, body = read("root", "", 403)
	absent("super without a role", body, "alpha", "zed")
	a, body = read("root", "?platform=chatops", 200)
	absent("super without a role", body, "alpha", "hidden-topic", "hush")
	if a.Total != 1 {
		t.Errorf("super, one access: %s", body)
	}
	// A call of the MCP server has no right of super administrator.
	code, out, _ := r.server.Call(ctx, auth.User{Name: "root", Role: auth.RoleReader, Super: true}, "GET", "/api/v1/audit/gestures?platform=chatops", nil)
	if code != 403 {
		t.Errorf("super through a call: %d %s", code, out)
	}
}

// The connections and the rights given are counted for who reads them, the rescue account once.
func TestAuditGesturesLogins(t *testing.T) {
	r := serveRoles(t, localClusters)
	ctx := context.Background()
	r.addLocal("dana", auth.RoleOperator, nil)
	r.addLocal("olga", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	for _, e := range []struct{ actor, action, target string }{
		{"rescue", "login.rescue", ""}, {"rescue", "login", ""}, {"cli", "user.role", "bob"},
	} {
		var details any
		if e.action == "user.role" {
			details = json.RawMessage(operatorGiven)
		}
		if err := r.st.Audit(ctx, e.actor, e.action, e.target, details); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) (auditGesturesAnswer, string) {
		t.Helper()
		status, body := r.must(name, localPassword).do("GET", "/api/v1/audit/gestures", nil)
		a := auditGesturesAnswer{gestureRowsAnswer: &gestureRowsAnswer{}}
		if err := json.Unmarshal([]byte(body), &a); err != nil || status != 200 {
			t.Fatalf("%s: %d %s", name, status, body)
		}
		return a, body
	}
	a, body := read("dana") // her own connection comes on top of that of the rescue account
	if a.Logins == nil || a.Logins.Total != 2 || a.Logins.People != 2 || a.OwnLogins != 1 || a.Total != 3 ||
		a.Rights == nil || a.Rights.Total != 1 || a.Rights.Entries[0].To != "bob" || !strings.Contains(body, `"rescue":true`) {
		t.Errorf("%s", body)
	}
	if _, body = read("olga"); !strings.Contains(body, `"logins":null`) || !strings.Contains(body, `"rights":null`) || strings.Contains(body, "bob") {
		t.Errorf("operator of a: %s", body)
	}
}

// Each entry says whether it lies outside the usual hours of its account, and each row what they are.
func TestAuditGesturesUsualHours(t *testing.T) {
	r := serveRoles(t, localClusters)
	ctx := context.Background()
	r.addLocal("dana", auth.RoleOperator, nil)
	now := r.clk.Now()
	put := func(at time.Time, actor string) { // the clock of a test does not go back: the date is written here
		t.Helper()
		if _, err := r.st.Meta.ExecContext(ctx, `INSERT INTO audit(ts, actor, action, target) VALUES (?, ?, 'action.topic.config', 'a/orders')`, at.UnixMilli(), actor); err != nil {
			t.Fatal(err)
		}
	}
	for d := 32; d >= 3; d-- {
		put(now.Add(-time.Duration(d)*24*time.Hour-2*time.Hour), "carol")
	}
	put(now.Add(-12*time.Hour), "carol") // ten hours from her usual one
	put(now.Add(-2*time.Hour), "carol")
	put(now.Add(-time.Hour), "newbie")
	status, body := r.must("dana", localPassword).do("GET", "/api/v1/audit/gestures", nil)
	a := auditGesturesAnswer{gestureRowsAnswer: &gestureRowsAnswer{}}
	if err := json.Unmarshal([]byte(body), &a); err != nil || status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	if a.KnownDays < 30 || a.Off == nil || a.Off.Entries != 3 || a.Off.People != 3 || a.Off.Judged < 3 || a.Off.Judged > a.Rows[0].Total+a.People { // carol at night, the newcomer, and dana who just came in
		t.Errorf("known %d, off %+v", a.KnownDays, a.Off)
	}
	for _, row := range a.Rows {
		switch row.Key {
		case "carol":
			if row.New || row.Days == nil || *row.Days != 30 || len(row.Usual) != 1 || row.Usual[0][1]-row.Usual[0][0] != 3*3600_000 {
				t.Errorf("carol: new %v, days %v, usual %v", row.New, row.Days, row.Usual)
			}
		case "newbie":
			if !row.New || row.Usual != nil {
				t.Errorf("newbie: %+v", row)
			}
		}
	}
}

// A note about no cluster has a slash in its target: "note" is not the name of a cluster.
func TestGestureRowsNoteWithoutCluster(t *testing.T) {
	r := serveRoles(t, localClusters)
	ctx := context.Background()
	for _, target := range []string{"note/7", "a/note/8"} {
		if err := r.st.Audit(ctx, "carol", "note.create", target, nil); err != nil {
			t.Fatal(err)
		}
	}
	h := &handlers{s: r.server, reg: r.reg}
	now := r.clk.Now().UnixMilli()
	a, err := h.gestureRows(ctx, api.AuditReader{}, gestureRowsQuery{show: api.ShowAll, byCluster: true, rows: 12, cols: 60, from: now - 3600_000, to: now + 1})
	if err != nil {
		t.Fatal(err)
	}
	if got := gestureKeys(a); !slices.Equal(got, []string{":", ":a"}) {
		t.Errorf("by cluster: %v", got)
	}
}
