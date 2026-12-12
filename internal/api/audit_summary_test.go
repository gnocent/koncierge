package api

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"koncierge/internal/auth"
)

// The summary counts what the list holds, bounds the period to 30 days and says so, counts nothing for a text, counts the changes of
// the collection, and is for whoever may read the list.
func TestAuditSummary(t *testing.T) {
	e := localEnv(t)
	ctx := context.Background()
	e.st.Audit(ctx, "dave", "user.passwd", "dave", nil)
	e.st.Audit(ctx, "dave", "user.passwd", "dave", nil)
	e.addLocal("dave", auth.RoleOperator)
	e.addLocal("rita", auth.RoleReader)
	e.srv.SetAuditSummary(func(ctx context.Context, req AuditSummaryRequest) (AuditChangeSummary, error) {
		return AuditChangeSummary{Total: 3, Families: map[string]int{"acl": 3}, Columns: []AuditChangeColumn{{Start: req.From, Total: 3, Families: map[string]int{"acl": 3}}},
			Retention: []AuditChangeRetention{{Cluster: "north", Days: 7, Reachable: false}}}, nil
	})
	dave, _, _ := e.login("dave", testPassword)
	rita, _, _ := e.login("rita", testPassword)
	get := func(cookie interface{}, path string) (int, map[string]any) {
		t.Helper()
		rec := e.do(call{method: "GET", path: path, cookie: dave})
		if cookie == rita {
			rec = e.do(call{method: "GET", path: path, cookie: rita})
		}
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	if code, _ := get(rita, "/api/v1/audit/summary"); code != 403 {
		t.Fatalf("a reader reads the summary of the journal: %d", code)
	}
	code, out := get(dave, "/api/v1/audit/summary?from=1&changes=1")
	if code != 200 || out["clamped"] != true || out["days"] != float64(SummaryDays) || out["counts"] != true {
		t.Fatalf("long period: %d %v", code, out)
	}
	if out["total"].(float64) < 5 {
		t.Fatalf("total lacks the gestures or the changes: %v", out["total"])
	}
	if ch := out["retention"].(map[string]any)["changes"].([]any); len(ch) != 1 || ch[0].(map[string]any)["reachable"] != false {
		t.Fatalf("retention of the changes: %v", out["retention"])
	}
	if code, out = get(dave, "/api/v1/audit/summary?q=passwd&changes=1"); code != 200 || out["counts"] != false || out["no_counts"] != "text" || out["total"].(float64) != 0 {
		t.Fatalf("a text counts nothing: %d %v", code, out)
	}
	if code, out = get(rita, "/api/v1/audit/summary?mine=1"); code != 200 {
		t.Fatalf("mine for a reader: %d %v", code, out)
	}
}

// The summary reads under the scope of the person: a cluster that is hidden from them is unknown (404), one they do not operate is
// refused, an operator of one cluster counts the entries of that cluster only, and the oldest date is the one of their scope.
func TestAuditSummaryFollowsTheScope(t *testing.T) {
	e := localEnv(t)
	ctx := context.Background()
	e.addWithRoles("olga", auth.RoleReader, map[string]auth.Role{"north": auth.RoleOperator, "south": auth.RoleReader, "secret": auth.RoleNone})
	e.st.Audit(ctx, "zed", "action.topic.create", "south/a", map[string]any{"state": "done"}) // the oldest of the journal, not hers
	e.clk.Advance(time.Hour)
	e.st.Audit(ctx, "zed", "action.topic.create", "secret/a", map[string]any{"state": "done"})
	e.st.Audit(ctx, "olga", "action.topic.create", "north/a", map[string]any{"state": "done"})
	e.st.Audit(ctx, "olga", "action.topic.create", "north/b", map[string]any{"state": "done"})
	olga, _, _ := e.login("olga", testPassword)
	get := func(path string) (int, map[string]any) {
		t.Helper()
		rec := e.do(call{method: "GET", path: path, cookie: olga})
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	code, out := get("/api/v1/audit/summary")
	if code != 200 || out["total"] != float64(2) {
		t.Fatalf("an operator of one cluster counts its entries only: %d %v", code, out)
	}
	cl, _ := out["clusters"].([]any)
	if len(cl) != 1 || cl[0].(map[string]any)["name"] != "north" {
		t.Errorf("clusters: %v", out["clusters"])
	}
	sum := 0.0
	for _, c := range out["columns"].([]any) {
		sum += c.(map[string]any)["total"].(float64)
	}
	if sum != 2 {
		t.Errorf("the columns add up to %v, not to the total", sum)
	}
	if code, _ = get("/api/v1/audit/summary?cluster=secret"); code != 404 {
		t.Errorf("a hidden cluster: %d", code)
	}
	if code, _ = get("/api/v1/audit/summary?cluster=south"); code != 403 {
		t.Errorf("a cluster she does not operate: %d", code)
	}
	old := func(o map[string]any) float64 {
		g := o["retention"].(map[string]any)["gestures"].(map[string]any)
		v, _ := g["oldest"].(float64)
		return v
	}
	_, scoped := get("/api/v1/audit/summary")
	_, mine := get("/api/v1/audit/summary?mine=1")
	journal := float64(e.clk.Now().UnixMilli() - int64(time.Hour/time.Millisecond))
	if old(scoped) <= journal || old(mine) <= journal {
		t.Errorf("the oldest date lies on the whole journal: scope %v, mine %v, journal %v", old(scoped), old(mine), journal)
	}
}
