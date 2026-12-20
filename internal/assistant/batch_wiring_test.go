package assistant

import (
	"net/http"
	"strings"
	"sync"
	"testing"

	"koncierge/internal/api"
)

// batchProbe adds a route and a tool to the bench: the tool reads the route, which says the
// batch and the source that the request carries, as the writes of a tool would see them.
func batchProbe(b *bench) (seen func() [][2]string) {
	var mu sync.Mutex
	var got [][2]string
	b.srv.Handle("GET /api/v1/probe/batch", api.Reader, func(w http.ResponseWriter, r *http.Request) {
		batch, source := api.BatchOf(r)
		mu.Lock()
		got = append(got, [2]string{batch, source})
		mu.Unlock()
		api.WriteJSON(w, http.StatusOK, map[string]string{"batch": batch})
	})
	b.cat.add(&Tool{Name: "probe_batch", Description: "test probe", Params: map[string]any{"type": "object"},
		run: func(x *exec, a args) (any, error) {
			var out map[string]string
			err := x.get("/probe/batch", nil, &out)
			return out, err
		}})
	return func() [][2]string { mu.Lock(); defer mu.Unlock(); return append([][2]string(nil), got...) }
}

// The tools called while one message of the chat is answered share one batch, from the source
// "assistant".
func TestBatchWiringChat(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	seen := batchProbe(b)
	fake := &fakeLLM{}
	fake.script = func(msgs []map[string]any) (int, string) {
		tools := 0
		for _, m := range msgs {
			if m["role"] == "tool" {
				tools++
			}
		}
		if tools < 2 {
			return 200, callTool("c"+string(rune('1'+tools)), "probe_batch", `{}`)
		}
		return 200, say("done")
	}
	srv := b.chatServer(fake.serve(t))
	if code, _, raw := ask(t, srv, `{"messages":[{"role":"user","content":"probe twice"}]}`); code != 200 {
		t.Fatalf("chat: %d %s", code, raw)
	}
	got := seen()
	if len(got) != 2 || got[0][0] == "" || got[0][0] != got[1][0] || got[0][1] != "assistant" || got[1][1] != "assistant" {
		t.Errorf("chat batches: %v", got)
	}
}

// Two calls of the MCP server are two batches, from the source "mcp".
func TestBatchWiringMCP(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	seen := batchProbe(b)
	srv := b.mcpServer(true)
	v := map[string]string{"MCP-Protocol-Version": "2025-06-18"}
	for i := 0; i < 2; i++ {
		code, body := post(t, srv, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"probe_batch","arguments":{}}}`, v)
		if code != 200 || strings.Contains(body, `"isError":true`) {
			t.Fatalf("tools/call: %d %s", code, body)
		}
	}
	got := seen()
	if len(got) != 2 || got[0][0] == "" || got[0][0] == got[1][0] || got[0][1] != "mcp" || got[1][1] != "mcp" {
		t.Errorf("mcp batches: %v", got)
	}
}
