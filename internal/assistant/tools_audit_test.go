package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/auth"
)

// The tool of the journal gives gestures, readings and the person's own actions; a reading says how much and never the filters
// typed; a cluster the person has no role on is not in it.
func TestAuditTool(t *testing.T) {
	b := newBenchAccounts(t, `auth: {mode: local}
clusters:
  - {id: a, sim: small}
  - {id: b, sim: small}
`)
	b.collect(4)
	ctx := context.Background()
	b.addLocal("ops", auth.RoleOperator, map[string]string{"a": "none"}) // operates b, has no role on a
	b.addLocal("lena", auth.RoleReader, nil)
	b.st.Audit(ctx, "ops", "action.topic.config", "b/orders", map[string]any{"before": map[string]any{"retention.ms": "1"}, "after": map[string]any{"retention.ms": "2"}, "state": "done"})
	b.st.Audit(ctx, "ops", "messages.read", "b/orders/2", map[string]any{"read": 50, "from": 10, "next": 60, "key": "SECRET-KEY", "value": "SECRET-VALUE"})
	b.st.Audit(ctx, "ops", "action.topic.delete", "a/hidden", map[string]any{"state": "done"})
	b.st.Audit(ctx, "dave", "approval.refuse", "b/orders", map[string]any{"kind": "topic.delete", "requested_by": "lena", "reason": "not now"})
	srv := b.mcpServer(true)
	run := func(user, tool, args string) string {
		t.Helper()
		token, _, err := b.svc.CreateToken(ctx, user, "t-"+tool)
		if err != nil {
			t.Fatal(err)
		}
		_, body := post(t, srv, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+tool+`","arguments":`+args+`}}`,
			map[string]string{"Authorization": "Bearer " + token, "MCP-Protocol-Version": "2025-06-18"})
		a := decode(t, body)
		if a.Result.IsError || len(a.Result.Content) == 0 {
			t.Fatalf("%s: %s", tool, body)
		}
		return a.Result.Content[0].Text
	}
	out := run("ops", "audit", `{"since":"-48h"}`)
	for _, want := range []string{`"action":"action.topic.config"`, `"nature":"gesture"`, `"family":"topics"`, `"way":"interface"`, `"retention.ms":"2"`, `"nature":"read"`, `"read":50`} {
		if !strings.Contains(out, want) {
			t.Errorf("ops: no %s in %s", want, out)
		}
	}
	for _, leak := range []string{"SECRET-KEY", "SECRET-VALUE", "a/hidden", `"hidden"`} {
		if strings.Contains(out, leak) {
			t.Errorf("ops reads %q: %s", leak, out)
		}
	}
	var ans struct {
		Items []map[string]any `json:"items"`
	}
	json.Unmarshal([]byte(run("ops", "audit", `{"since":"-48h","nature":"reads"}`)), &ans)
	for _, it := range ans.Items { // the call of this tool is one, it is in the journal too
		if it["nature"] != "read" {
			t.Errorf("reads: %v", it)
		}
	}
	if len(ans.Items) != 2 {
		t.Errorf("reads: %v", ans.Items)
	}
	// The person's own actions: a reader has them, with the decision taken by someone else on her request.
	mine := run("lena", "audit", `{"actor":"me","since":"-48h"}`)
	if !strings.Contains(mine, `"requested_by":"lena"`) || !strings.Contains(mine, `"reason":"not now"`) || strings.Contains(mine, "retention") {
		t.Errorf("lena: %s", mine)
	}
	// A reader has no journal of the clusters.
	token, _, _ := b.svc.CreateToken(ctx, "lena", "t2")
	_, body := post(t, srv, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"audit","arguments":{}}}`,
		map[string]string{"Authorization": "Bearer " + token, "MCP-Protocol-Version": "2025-06-18"})
	if a := decode(t, body); !a.Result.IsError {
		t.Errorf("a reader reads the journal of the clusters: %s", body)
	}
}
