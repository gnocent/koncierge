package assistant

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"koncierge/internal/config"
)

// mcpServer serves the routes of b with the MCP server on.
func (b *bench) mcpServer(on bool) *httptest.Server {
	Register(b.srv, b.cat, config.Assistant{MCP: on})
	srv := httptest.NewServer(b.srv)
	b.t.Cleanup(srv.Close)
	return srv
}

func post(t *testing.T, srv *httptest.Server, body string, header map[string]string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", srv.URL+"/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

type rpcAnswer struct {
	ID     int `json:"id"`
	Result struct {
		ProtocolVersion string `json:"protocolVersion"`
		ServerInfo      struct{ Name string }
		Tools           []struct {
			Name        string         `json:"name"`
			InputSchema map[string]any `json:"inputSchema"`
		}
		Content []struct{ Type, Text string }
		IsError bool `json:"isError"`
	}
	Error *rpcError
}

func decode(t *testing.T, body string) rpcAnswer {
	t.Helper()
	var a rpcAnswer
	if err := json.Unmarshal([]byte(body), &a); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	return a
}

func TestMCP(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	srv := b.mcpServer(true)

	// The handshake: the version of the client when served, else the newest.
	for asked, want := range map[string]string{"2025-03-26": "2025-03-26", "2025-06-18": "2025-06-18", "2099-01-01": mcpVersions[0]} {
		code, body := post(t, srv, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"`+asked+`","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`, nil)
		if a := decode(t, body); code != 200 || a.Result.ProtocolVersion != want || a.Result.ServerInfo.Name != "koncierge" {
			t.Errorf("initialize %s: %d %s", asked, code, body)
		}
	}
	if code, body := post(t, srv, `{"jsonrpc":"2.0","method":"notifications/initialized"}`, nil); code != 202 || body != "" {
		t.Errorf("notification: %d %q", code, body)
	}
	v := map[string]string{"MCP-Protocol-Version": "2025-06-18"}
	code, body := post(t, srv, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, v)
	list := decode(t, body)
	if code != 200 || len(list.Result.Tools) != len(b.cat.Tools()) {
		t.Fatalf("tools/list: %d %s", code, body)
	}
	for _, tool := range list.Result.Tools {
		if tool.InputSchema["type"] != "object" {
			t.Errorf("%s: schema %v", tool.Name, tool.InputSchema)
		}
	}

	// A call: the JSON of the tool as text, with absolute links.
	code, body = post(t, srv, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_topics","arguments":{"limit":2}}}`, v)
	call := decode(t, body)
	if code != 200 || call.Result.IsError || len(call.Result.Content) != 1 || !strings.Contains(call.Result.Content[0].Text, `"link":"`+srv.URL+`/c/demo/t/`) {
		t.Errorf("tools/call: %d %s", code, body)
	}
	// An error of the tool is a result for the model, flagged.
	_, body = post(t, srv, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"topic_detail","arguments":{"topic":"missing"}}}`, v)
	if a := decode(t, body); !a.Result.IsError || !strings.Contains(a.Result.Content[0].Text, "not_found") {
		t.Errorf("tool error: %s", body)
	}
	// Errors of the protocol.
	for req, want := range map[string]int{
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"execute"}}`: rpcInvalidParams,
		`{"jsonrpc":"2.0","id":6,"method":"resources/list"}`:                         rpcNoMethod,
		`{"jsonrpc":"1.0","id":7,"method":"ping"}`:                                   rpcInvalidRequest,
		`{"jsonrpc":`: rpcParse,
	} {
		if _, body := post(t, srv, req, v); decode(t, body).Error == nil || decode(t, body).Error.Code != want {
			t.Errorf("%s: %s, want %d", req, body, want)
		}
	}
	// A batch of the 2025-03-26 protocol: one answer per request.
	_, body = post(t, srv, `[{"jsonrpc":"2.0","id":8,"method":"ping"},{"jsonrpc":"2.0","method":"notifications/initialized"},{"jsonrpc":"2.0","id":9,"method":"ping"}]`, nil)
	var batch []rpcAnswer
	if err := json.Unmarshal([]byte(body), &batch); err != nil || len(batch) != 2 || batch[0].ID != 8 || batch[1].ID != 9 {
		t.Errorf("batch: %s", body)
	}
	if code, _ := post(t, srv, `{"jsonrpc":"2.0","id":10,"method":"ping"}`, map[string]string{"MCP-Protocol-Version": "1999-01-01"}); code != 400 {
		t.Errorf("unknown version: %d", code)
	}
	if code, _ := post(t, srv, `{"jsonrpc":"2.0","id":11,"method":"ping"}`, map[string]string{"Origin": "https://evil.example"}); code != 403 {
		t.Errorf("another site: %d", code)
	}
	resp, err := http.Get(srv.URL + "/mcp")
	if err != nil || resp.StatusCode != 405 {
		t.Errorf("GET /mcp: %v %v", resp.StatusCode, err)
	}

	// Every call of a tool is in the journal, failed or not.
	entries, _ := b.st.Audits(context.Background(), 10, 0)
	var calls []string
	for _, e := range entries {
		if e.Action == "assistant.tool" {
			calls = append(calls, e.Target+" "+string(e.Details))
		}
	}
	if len(calls) != 2 || !strings.Contains(strings.Join(calls, "\n"), `"via":"mcp"`) || !strings.Contains(strings.Join(calls, "\n"), "not_found") {
		t.Errorf("journal: %v", calls)
	}
}

func TestMCPOff(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	srv := b.mcpServer(false)
	if code, _ := post(t, srv, `{"jsonrpc":"2.0","id":1,"method":"ping"}`, nil); code == 200 || code == 202 {
		t.Errorf("POST /mcp while off: %d", code)
	}
}
