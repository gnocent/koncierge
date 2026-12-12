package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// A call that leaves the cluster out (as one does who sees a single cluster) is
// in the journal under the cluster it resolves to: the journal keeps the entries
// of a cluster, and the arguments in them, from an operator who has no role on it.
func TestACallWithoutAClusterIsInTheJournalOfTheClusterItResolvesTo(t *testing.T) {
	b := newBenchAccounts(t, `auth: {mode: local}
clusters:
  - {id: a, sim: small}
  - {id: b, sim: small}
`)
	b.collect(4)
	ctx := context.Background()
	b.addLocal("alice", auth.RoleNone, map[string]string{"a": "reader", "b": "none"}) // sees a only
	b.addLocal("ops", auth.RoleOperator, map[string]string{"a": "none"})              // operates the rest, not a
	token, _, err := b.svc.CreateToken(ctx, "alice", "claude")
	if err != nil {
		t.Fatal(err)
	}
	srv := b.mcpServer(true)
	bearer := map[string]string{"Authorization": "Bearer " + token, "MCP-Protocol-Version": "2025-06-18"}
	call := func(tool, args string) {
		t.Helper()
		_, body := post(t, srv, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+tool+`","arguments":`+args+`}}`, bearer)
		if a := decode(t, body); a.Result.IsError {
			t.Fatalf("%s: %s", tool, body)
		}
	}
	call("topic_detail", `{"topic":"orders"}`) // no cluster: a is the only one alice sees
	call("topic_detail", `{"cluster":"a","topic":"payments"}`)
	call("list_clusters", `{}`) // about no cluster

	entries, err := b.st.Audits(ctx, 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	var targets []string
	for _, e := range entries {
		if e.Action == "assistant.tool" {
			targets = append(targets, e.Target)
		}
	}
	if got, want := strings.Join(targets, " "), "list_clusters a/topic_detail a/topic_detail"; got != want {
		t.Errorf("targets %q, want %q", got, want)
	}

	// What an operator without a role on a reads of the journal has nothing of a.
	p := signIn(t, srv, "ops")
	status, raw := p.do("GET", "/api/v1/audit?limit=50", nil)
	var read []store.AuditEntry
	if err := json.Unmarshal([]byte(raw), &read); err != nil || status != 200 {
		t.Fatalf("audit: %d %s", status, raw)
	}
	for _, e := range read {
		if e.Action == "assistant.tool" && e.Target != "list_clusters" {
			t.Errorf("ops reads a call about a: %+v %s", e, e.Details)
		}
	}
}
