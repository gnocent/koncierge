package api

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// "Mes actions" is for every account: a reader sees what concerns them (their tool calls, their refusals, the decisions on their
// requests, even by someone else) and nothing of the others; each entry falls in one way in only.
func TestAuditMine(t *testing.T) {
	e := localEnv(t)
	e.srv.SetClusterLookup(func(id string) bool { return id == "atelier" || id == "rewind" || id == "vault" })
	ctx := context.Background()
	put := func(actor, action, target string, d any) int64 {
		if err := e.st.Audit(ctx, actor, action, target, d); err != nil {
			t.Fatal(err)
		}
		var id int64
		e.st.Meta.QueryRow(`SELECT max(id) FROM audit`).Scan(&id)
		return id
	}
	own1 := put("lena", "assistant.tool", "atelier/list_topics", map[string]any{"via": "mcp", "token": "dashboard-bot"}) // assistant
	other := put("bob", "assistant.tool", "atelier/list_topics", map[string]any{"via": "mcp"})
	own2 := put("lena", "assistant.tool", "atelier/group_detail", map[string]any{"via": "panel", "platform": "agent-support"}) // platform
	own3 := put("lena", "action.failed.topic.config", "atelier/orders", map[string]any{"error": "TOPIC_AUTHORIZATION_FAILED"}) // ui, denied
	asked := put("lena", "approval.request", "atelier/orders", map[string]any{"kind": "topic.delete", "reason": "cleanup"})
	refused := put("dave", "approval.refuse", "atelier/orders", map[string]any{"kind": "topic.delete", "requested_by": "lena", "reason": "not now"})
	decidedOther := put("dave", "approval.refuse", "atelier/other", map[string]any{"kind": "topic.delete", "requested_by": "bob"})
	typed := put("lena", "login.failure", "10.0.0.9", nil) // the name typed: another person's maybe
	own4 := put("lena", "login", "", nil)
	hidden := put("lena", "action.topic.create", "vault/secret", nil) // a cluster she has no role on
	e.addWithRoles("lena", auth.RoleReader, map[string]auth.Role{"vault": auth.RoleNone})
	cookie, _, code := e.login("lena", testPassword)
	if code != 200 {
		t.Fatal(code)
	}
	get := func(path string) ([]store.AuditEntry, int) {
		rec := e.do(call{method: "GET", path: path, cookie: cookie})
		var out []store.AuditEntry
		if rec.Code == 200 {
			json.Unmarshal(rec.Body.Bytes(), &out)
		}
		return out, rec.Code
	}
	got, code := get("/api/v1/audit/mine")
	loginNow := got[0].ID // her own session login, written by the request above
	if code != 200 {
		t.Fatal(code)
	}
	want := []int64{loginNow, own4, refused, asked, own3, own2, own1}
	if !slices.Equal(idsOf(got), want) {
		t.Errorf("mine: %v, want %v (not %d %d %d %d)", idsOf(got), want, other, decidedOther, typed, hidden)
	}
	// One way in each: the three blocks add up to the whole.
	total := 0
	for via, w := range map[string][]int64{"assistant": {own1}, "platform": {own2}, "ui": {loginNow, own4, refused, asked, own3}} {
		g, code := get("/api/v1/audit/mine?via=" + via)
		if code != 200 || !slices.Equal(idsOf(g), w) {
			t.Errorf("via=%s: %d %v, want %v", via, code, idsOf(g), w)
		}
		total += len(g)
	}
	if total != len(got) {
		t.Errorf("the blocks hold %d entries, the whole %d", total, len(got))
	}
	if g, _ := get("/api/v1/audit/mine?show=denied"); !slices.Equal(idsOf(g), []int64{own3}) {
		t.Errorf("denied: %v", idsOf(g))
	}
	if g, _ := get("/api/v1/audit/mine?show=changes"); len(g) != 0 {
		t.Errorf("changes: %v", idsOf(g))
	}
	if _, code := get("/api/v1/audit/mine?via=x"); code != 400 {
		t.Errorf("via=x: %d", code)
	}
	// The refusal of a request tells its reason to the person who made it.
	for _, en := range got {
		if en.ID == refused && string(en.Details) == "" {
			t.Error("the refusal lost its details")
		}
	}
	// The journal of the clusters stays closed to a reader.
	if _, code := get("/api/v1/audit"); code != 403 {
		t.Errorf("GET /audit for a reader: %d", code)
	}
}
