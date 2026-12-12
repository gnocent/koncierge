package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

func lastEntry(t *testing.T, e *env) store.AuditEntry {
	t.Helper()
	es, err := e.st.Audits(context.Background(), 1, 0)
	if err != nil || len(es) != 1 {
		t.Fatalf("last entry: %v %v", es, err)
	}
	return es[0]
}

func detailsOf(t *testing.T, en store.AuditEntry) map[string]any {
	t.Helper()
	var d map[string]any
	if err := json.Unmarshal(en.Details, &d); err != nil {
		t.Fatalf("%s: details %q: %v", en.Action, en.Details, err)
	}
	return d
}

// The way in of the caller is in every entry that the request writes: the name of the personal token for a call of /mcp with
// one, nothing for a session; the entry begun and finished keeps it and takes the result of the end.
func TestAuditEntriesSayTheTokenAndKeepItThroughFinish(t *testing.T) {
	e := bearerEnv(t)
	e.srv.HandleBearer("POST /mcp-act", func(w http.ResponseWriter, r *http.Request) {
		e.srv.Audit(r, "assistant.tool", "list_clusters", map[string]any{"via": "mcp"})
		id, err := e.srv.AuditBegin(r, "action.started.topic.create", "c/t", map[string]any{"state": "started", "gone": 1})
		if err != nil {
			t.Error(err)
		}
		e.srv.AuditFinish(r, id, "action.topic.create", map[string]any{"state": "done", "gone": nil, "result": "ok"})
		w.WriteHeader(http.StatusNoContent)
	})
	e.addLocal("alice", auth.RoleOperator)
	alice, acsrf, _ := e.login("alice", testPassword)
	tc := e.createToken(alice, acsrf, "ci-deploy")
	rec := e.do(call{method: "POST", path: "/mcp-act", body: `{}`, header: map[string]string{"Content-Type": "application/json", "Authorization": "Bearer " + tc.Secret}})
	if rec.Code != 204 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	es, _ := e.st.Audits(context.Background(), 2, 0)
	if len(es) != 2 {
		t.Fatal(es)
	}
	tool, act := detailsOf(t, es[1]), detailsOf(t, es[0])
	if es[1].Action != "assistant.tool" || tool["token"] != "ci-deploy" || tool["via"] != "mcp" {
		t.Errorf("the call of a tool: %s %v", es[1].Action, tool)
	}
	if es[0].Action != "action.topic.create" || act["token"] != "ci-deploy" || act["state"] != "done" || act["result"] != "ok" {
		t.Errorf("begin then finish: %s %v", es[0].Action, act)
	}
	if _, kept := act["gone"]; kept {
		t.Errorf("a key written null at the end stays: %v", act)
	}
}

// A call in process of a tool of the assistant says so in the entries it writes; the entry that a person at the screen writes does
// not; the token of the caller goes through.
func TestAuditOfACallInProcessSaysTheAssistant(t *testing.T) {
	e := bearerEnv(t)
	e.srv.Handle("POST /api/v1/probe", Reader, func(w http.ResponseWriter, r *http.Request) {
		e.srv.Audit(r, "probe.done", "", map[string]any{"n": 1})
		e.srv.Audit(r, "probe.says", "", map[string]any{"via": "panel"})
		w.WriteHeader(http.StatusNoContent)
	})
	e.addLocal("alice", auth.RoleOperator)
	me := auth.User{Name: "alice", Role: auth.RoleOperator, Token: "ci"}
	if code, _, _ := e.srv.Call(context.Background(), me, "POST", "/api/v1/probe", map[string]int{}); code != 204 {
		t.Fatal(code)
	}
	es, _ := e.st.Audits(context.Background(), 2, 0)
	if d := detailsOf(t, es[1]); d["via"] != "assistant" || d["token"] != "ci" || d["n"] != float64(1) {
		t.Errorf("an entry of a call in process: %v", d)
	}
	if d := detailsOf(t, es[0]); d["via"] != "panel" {
		t.Errorf("a way already said is kept: %v", d)
	}
	cookie, csrf, _ := e.login("alice", testPassword)
	e.do(call{method: "POST", path: "/api/v1/probe", body: `{}`, cookie: cookie, csrf: csrf})
	es, _ = e.st.Audits(context.Background(), 2, 0)
	if d := detailsOf(t, es[1]); d["via"] != nil || d["token"] != nil {
		t.Errorf("an entry of a session: %v", d)
	}
}
