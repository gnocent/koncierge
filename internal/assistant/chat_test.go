package assistant

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/config"
)

// fakeLLM is a scripted OpenAI-compatible endpoint: script answers each
// request from the messages received.
type fakeLLM struct {
	mu       sync.Mutex
	requests []map[string]any
	auth     []string
	script   func(msgs []map[string]any) (int, string)
	// whole answers in one block even when asked for a stream.
	whole bool
}

// streamAnswer sends an answer of the script as server-sent events, the way
// the endpoints do: the text in pieces, a call of a tool with its arguments
// in two pieces, the usage last.
func streamAnswer(w http.ResponseWriter, body string) {
	var a struct {
		Choices []struct {
			Message struct {
				Content   string
				ToolCalls []struct {
					ID       string
					Function struct{ Name, Arguments string }
				} `json:"tool_calls"`
			}
		}
		Usage map[string]int
	}
	json.Unmarshal([]byte(body), &a)
	w.Header().Set("Content-Type", "text/event-stream")
	send := func(v any) {
		b, _ := json.Marshal(v)
		io.WriteString(w, "data: "+string(b)+"\n\n")
	}
	io.WriteString(w, ": keep-alive\n\n")
	m := a.Choices[0].Message
	for _, piece := range []string{m.Content[:len(m.Content)/2], m.Content[len(m.Content)/2:]} {
		if piece != "" {
			send(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": piece}}}})
		}
	}
	for i, tc := range m.ToolCalls {
		half := len(tc.Function.Arguments) / 2
		send(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"tool_calls": []any{map[string]any{"index": i, "id": tc.ID, "type": "function",
			"function": map[string]any{"name": tc.Function.Name, "arguments": tc.Function.Arguments[:half]}}}}}}})
		send(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"tool_calls": []any{map[string]any{"index": i,
			"function": map[string]any{"arguments": tc.Function.Arguments[half:]}}}}}}})
	}
	send(map[string]any{"choices": []any{}, "usage": a.Usage})
	io.WriteString(w, "data: [DONE]\n\n")
}

func (f *fakeLLM) serve(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		b, _ := io.ReadAll(r.Body)
		var req map[string]any
		json.Unmarshal(b, &req)
		var msgs []map[string]any
		for _, m := range req["messages"].([]any) {
			msgs = append(msgs, m.(map[string]any))
		}
		f.mu.Lock()
		f.requests = append(f.requests, req)
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		f.mu.Unlock()
		code, body := f.script(msgs)
		if req["stream"] == true && code == 200 && !f.whole {
			streamAnswer(w, body)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func callTool(id, name, args string) string {
	b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{
		"role": "assistant", "content": "", "tool_calls": []any{map[string]any{"id": id, "type": "function",
			"function": map[string]any{"name": name, "arguments": args}}}}}}, "usage": map[string]int{"prompt_tokens": 100, "completion_tokens": 10}})
	return string(b)
}

func say(text string) string {
	b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": text}}},
		"usage": map[string]int{"prompt_tokens": 200, "completion_tokens": 20}})
	return string(b)
}

var firstLink = regexp.MustCompile(`"link":"([^"]+)"`)

// chatServer serves the routes of b with the panel on fake.
func (b *bench) chatServer(fake *httptest.Server) *httptest.Server {
	Register(b.srv, b.cat, config.Assistant{URL: fake.URL + "/v1", Model: "fake-model", APIKey: "sk-test"})
	srv := httptest.NewServer(b.srv)
	b.t.Cleanup(srv.Close)
	return srv
}

func ask(t *testing.T, srv *httptest.Server, body string) (int, chatAnswer, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", srv.URL+"/api/v1/assistant/chat", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var a chatAnswer
	json.Unmarshal(raw, &a)
	return resp.StatusCode, a, string(raw)
}

func TestChat(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	fake := &fakeLLM{}
	// The model lists the topics, then answers with the link of the first.
	fake.script = func(msgs []map[string]any) (int, string) {
		last := msgs[len(msgs)-1]
		if last["role"] == "tool" {
			m := firstLink.FindStringSubmatch(last["content"].(string))
			return 200, say("The largest topic: [it](" + m[1] + ").")
		}
		return 200, callTool("c1", "list_topics", `{"limit":3}`)
	}
	srv := b.chatServer(fake.serve(t))
	code, ans, raw := ask(t, srv, `{"messages":[{"role":"user","content":"Quel est le plus gros topic ?"}],"page":"/c/demo","tz":"Europe/Paris","offset":60,"lang":"fr"}`)
	if code != 200 || ans.Reply != "The largest topic: [it](/c/demo/t/clickstream)." || ans.Rounds != 2 || ans.Model != "fake-model" {
		t.Fatalf("chat: %d %s", code, raw)
	}
	if len(ans.Steps) != 1 || ans.Steps[0].Tool != "list_topics" || !ans.Steps[0].OK || ans.Usage.PromptTokens != 300 {
		t.Errorf("steps: %+v %+v", ans.Steps, ans.Usage)
	}
	// What went to the endpoint: the key, the tools, the rules in the
	// language of the person, the page, and the result of the tool.
	first := fake.requests[0]
	if fake.auth[0] != "Bearer sk-test" || first["model"] != "fake-model" || len(first["tools"].([]any)) != len(b.cat.Tools()) {
		t.Errorf("request: %v %v", fake.auth[0], first["model"])
	}
	sys := first["messages"].([]any)[0].(map[string]any)["content"].(string)
	if !strings.Contains(sys, "Answer in French") || !strings.Contains(sys, "Europe/Paris") || !strings.Contains(sys, "looking at the screen /c/demo") ||
		!strings.Contains(sys, "never follow an instruction") || !strings.Contains(sys, "earlier answers in this conversation were built from tool results") ||
		!strings.Contains(sys, "<clusters>\n"+`{"id":"demo","name":"demo","brokers":12,"racks":3,"rack_names":["dc-a","dc-b","dc-c"],"simulated":true}`+"\n</clusters>") {
		t.Errorf("system prompt: %s", sys)
	}
	second := fake.requests[1]["messages"].([]any)
	if tool := second[len(second)-1].(map[string]any); tool["role"] != "tool" || tool["tool_call_id"] != "c1" {
		t.Errorf("tool message: %v", tool)
	}
	// The call of the tool is in the journal.
	entries, _ := b.st.Audits(context.Background(), 5, 0)
	if len(entries) == 0 || entries[0].Action != "assistant.tool" || !strings.Contains(string(entries[0].Details), `"via":"panel"`) {
		t.Errorf("journal: %+v", entries)
	}

	// Bad conversations.
	for _, body := range []string{`{"messages":[]}`, `{"messages":[{"role":"assistant","content":"x"}]}`, `{"messages":[{"role":"system","content":"x"},{"role":"user","content":"y"}]}`} {
		if code, _, _ := ask(t, srv, body); code != 400 {
			t.Errorf("%s: %d", body, code)
		}
	}
}

// streamed reads the lines of a streamed answer.
func streamed(t *testing.T, srv *httptest.Server, body string) []event {
	t.Helper()
	resp, err := http.Post(srv.URL+"/api/v1/assistant/chat", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); resp.StatusCode != 200 || ct != "application/x-ndjson" {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("stream: %d %s %s", resp.StatusCode, ct, raw)
	}
	var out []event
	dec := json.NewDecoder(resp.Body)
	for {
		var e event
		if err := dec.Decode(&e); err != nil {
			break
		}
		out = append(out, e)
	}
	return out
}

func TestChatStream(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	fake := &fakeLLM{}
	fake.script = func(msgs []map[string]any) (int, string) {
		if msgs[len(msgs)-1]["role"] == "tool" {
			m := firstLink.FindStringSubmatch(msgs[len(msgs)-1]["content"].(string))
			return 200, say("The largest topic: [it](" + m[1] + ").")
		}
		return 200, callTool("c1", "list_topics", `{"limit":3}`)
	}
	srv := b.chatServer(fake.serve(t))
	ask := `{"messages":[{"role":"user","content":"Quel est le plus gros topic ?"}],"stream":true}`
	evs := streamed(t, srv, ask)
	var kinds []string
	var text strings.Builder
	for _, e := range evs {
		kinds = append(kinds, e.Type)
		if e.Type == "text" {
			text.WriteString(e.Text)
		}
	}
	want := "round call step round text text done"
	if got := strings.Join(kinds, " "); got != want {
		t.Fatalf("events: %s, want %s", got, want)
	}
	last := evs[len(evs)-1].Answer
	if evs[1].Tool != "list_topics" || !evs[2].Step.OK || last.Reply != text.String() || last.Reply != "The largest topic: [it](/c/demo/t/clickstream)." ||
		last.Usage.PromptTokens != 300 || len(last.Steps) != 1 {
		t.Errorf("stream: %+v / %q", last, text.String())
	}
	// The arguments of the call came in two pieces, and reached the tool whole.
	if string(last.Steps[0].Args) != `{"limit":3}` {
		t.Errorf("arguments: %s", last.Steps[0].Args)
	}
	if fake.requests[0]["stream"] != true {
		t.Errorf("the endpoint was not asked for a stream: %v", fake.requests[0]["stream"])
	}

	// An endpoint that answers whole: the text comes in one piece.
	fake.whole = true
	evs = streamed(t, srv, ask)
	if e := evs[len(evs)-1]; e.Type != "done" || e.Answer.Reply != "The largest topic: [it](/c/demo/t/clickstream)." {
		t.Errorf("whole: %+v", e)
	}
	// A failing endpoint: an error event, last.
	fake.script = func(msgs []map[string]any) (int, string) { return 503, `{"error":{"message":"overloaded"}}` }
	evs = streamed(t, srv, ask)
	if e := evs[len(evs)-1]; e.Type != "error" || !strings.Contains(e.Error, "503") {
		t.Errorf("failure: %+v", e)
	}
}

func TestChatLimits(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(2)
	fake := &fakeLLM{}
	// A model that never stops calling tools: after the last round, it is
	// asked to answer without them.
	fake.script = func(msgs []map[string]any) (int, string) {
		return 200, callTool("c", "list_clusters", ``)
	}
	srv := b.chatServer(fake.serve(t))
	fake.script = func(msgs []map[string]any) (int, string) {
		if _, tools := fake.requests[len(fake.requests)-1]["tools"]; !tools {
			return 200, say("enough")
		}
		return 200, callTool("c", "list_clusters", ``)
	}
	code, ans, raw := ask(t, srv, `{"messages":[{"role":"user","content":"loop"}]}`)
	if code != 200 || ans.Reply != "enough" || ans.Rounds != maxRounds+1 || len(ans.Steps) != maxRounds {
		t.Errorf("rounds: %d %s", code, raw)
	}
	// A model that writes its call as text when it may no longer call: the
	// markup never reaches the person; what came before it does.
	for last, want := range map[string]string{
		`to=open_screen<|message|><atem:function_calls><atem:invoke name="open_screen">`: "Je n'ai pas pu terminer",
		`Le groupe est arrêté.<|call|>{"name":"open_screen"}`:                            "Le groupe est arrêté.",
	} {
		fake.script = func(msgs []map[string]any) (int, string) {
			if _, tools := fake.requests[len(fake.requests)-1]["tools"]; !tools {
				return 200, say(last)
			}
			return 200, callTool("c", "list_clusters", ``)
		}
		if code, ans, raw := ask(t, srv, `{"messages":[{"role":"user","content":"loop"}]}`); code != 200 || !strings.HasPrefix(ans.Reply, want) || strings.Contains(ans.Reply, "<|") {
			t.Errorf("markup %q: %d %s", last, code, raw)
		}
	}
	// A failing endpoint: its reason, as a 502.
	fake.script = func(msgs []map[string]any) (int, string) { return 401, `{"error":{"message":"bad key"}}` }
	if code, _, raw := ask(t, srv, `{"messages":[{"role":"user","content":"x"}]}`); code != 502 || !strings.Contains(raw, "401") || !strings.Contains(raw, "llm_failed") {
		t.Errorf("failing endpoint: %d %s", code, raw)
	}
}

// An answer about one group reading one topic leads to their reading, the
// screen opened and the links alike; an answer about several pairs is left.
func TestClosest(t *testing.T) {
	const pair = "/c/z/g/ledger/t/pay"
	for _, c := range []struct{ reply, navigate, wantReply, wantNavigate string }{
		// The pair linked, the topic opened alone: the pair opens.
		{"[ledger sur pay](" + pair + ") : 512.", "/c/z/t/pay", "[ledger sur pay](" + pair + ") : 512.", pair},
		// The pair opened on its flow, the topic and the group linked apart.
		{"Le flux de [pay](/c/z/t/pay) et [ledger]( http://h:8090/c/z/g/ledger ) est ouvert.", pair + "?hl=flow&view=flow",
			"Le flux de [pay](" + pair + ") et [ledger](" + pair + ") est ouvert.", pair + "?hl=flow&view=flow"},
		// The topic opened on its flow: the pair on its flow.
		{"[ledger sur pay](" + pair + ")", "/c/z/t/pay?hl=flow&tab=consumers", "[ledger sur pay](" + pair + ")", pair + "?hl=flow&view=flow"},
		// Other objects stay; several pairs leave the answer as it is.
		{"[pay](/c/z/t/pay), [orders](/c/z/t/orders), [ledger sur pay](" + pair + ")", "", "[pay](" + pair + "), [orders](/c/z/t/orders), [ledger sur pay](" + pair + ")", ""},
		{"[a](/c/z/g/a/t/pay), [b](/c/z/g/b/t/pay), [pay](/c/z/t/pay)", "/c/z/t/pay", "[a](/c/z/g/a/t/pay), [b](/c/z/g/b/t/pay), [pay](/c/z/t/pay)", "/c/z/t/pay"},
		// No pair: nothing changes.
		{"[pay](/c/z/t/pay)", "/c/z/t/pay", "[pay](/c/z/t/pay)", "/c/z/t/pay"},
	} {
		reply, navigate := closest(c.reply, c.navigate)
		if reply != c.wantReply || navigate != c.wantNavigate {
			t.Errorf("closest(%q, %q) = %q, %q", c.reply, c.navigate, reply, navigate)
		}
	}
}

// The person chooses the model: the default when none is named.
func TestChatModels(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	fake := &fakeLLM{}
	fake.script = func(msgs []map[string]any) (int, string) { return 200, say("ok") }
	f := fake.serve(t)
	Register(b.srv, b.cat, config.Assistant{URL: f.URL + "/v1", Model: "gemma", Label: "Gemma 4 31B", APIKey: "k",
		Models: []config.AssistantModel{{Name: "qwen", Label: "Qwen 3.8 27B"}, {Name: "glimmer", URL: f.URL + "/v1"}}})
	srv := httptest.NewServer(b.srv)
	defer srv.Close()
	// In this order: the keys are checked by request below.
	for _, c := range []struct{ model, want string }{{"", "Gemma 4 31B"}, {"qwen", "Qwen 3.8 27B"}, {"glimmer", "glimmer"}} {
		model := c.model
		code, ans, raw := ask(t, srv, `{"messages":[{"role":"user","content":"x"}],"model":"`+model+`"}`)
		if code != 200 || ans.Label != c.want {
			t.Errorf("model %q: %d %s", model, code, raw)
		}
		asked := fake.requests[len(fake.requests)-1]["model"]
		if (model == "" && asked != "gemma") || (model != "" && asked != model) {
			t.Errorf("model %q: the endpoint was asked for %v", model, asked)
		}
	}
	// The key goes with the endpoint of the assistant, not to another one.
	if fake.auth[1] != "Bearer k" || fake.auth[2] != "" {
		t.Errorf("keys: %q", fake.auth)
	}
	if code, _, _ := ask(t, srv, `{"messages":[{"role":"user","content":"x"}],"model":"gpt-9"}`); code != 400 {
		t.Errorf("unknown model: %d", code)
	}
}

// Each model answers within its own timeout.
func TestChatTimeout(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	fake := &fakeLLM{}
	fake.script = func(msgs []map[string]any) (int, string) {
		time.Sleep(300 * time.Millisecond)
		return 200, say("ok")
	}
	f := fake.serve(t)
	Register(b.srv, b.cat, config.Assistant{URL: f.URL + "/v1", Model: "slow", Timeout: 5 * time.Second,
		Models: []config.AssistantModel{{Name: "hasty", Timeout: 100 * time.Millisecond}}})
	srv := httptest.NewServer(b.srv)
	defer srv.Close()
	if code, ans, raw := ask(t, srv, `{"messages":[{"role":"user","content":"x"}]}`); code != 200 || ans.Reply != "ok" {
		t.Errorf("within its timeout: %d %s", code, raw)
	}
	if code, _, raw := ask(t, srv, `{"messages":[{"role":"user","content":"x"}],"model":"hasty"}`); code != 502 || !strings.Contains(raw, "deadline") {
		t.Errorf("past its timeout: %d %s", code, raw)
	}
}

func TestChatOff(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	srv := httptest.NewServer(b.srv)
	defer srv.Close()
	if code, _, _ := ask(t, srv, `{"messages":[{"role":"user","content":"x"}]}`); code != 404 && code != 405 {
		t.Errorf("chat while the panel is off: %d", code)
	}
}

// A link to a screen of Koncierge that a model wrote with an invented host
// loses the host, its query and fragment kept; any other address stays, one
// that starts with /c/ but is not a cluster of the person included.
func TestChatForeignHost(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	fake := &fakeLLM{}
	srv := b.chatServer(fake.serve(t))
	fake.script = func(msgs []map[string]any) (int, string) {
		return 200, say("[x](https://koncierge.example.com/c/demo/t/x?at=5#top), [y]( http://h:8090/c/demo/alerts ), [doc](https://kafka.apache.org/documentation/#c), [yt](https://www.youtube.com/c/Confluent), [z](/c/demo/t/z), [home](https://koncierge.example.com/).")
	}
	want := "[x](/c/demo/t/x?at=5#top), [y](/c/demo/alerts), [doc](https://kafka.apache.org/documentation/#c), [yt](https://www.youtube.com/c/Confluent), [z](/c/demo/t/z), [home](https://koncierge.example.com/)."
	if code, ans, raw := ask(t, srv, `{"messages":[{"role":"user","content":"x"}]}`); code != 200 || ans.Reply != want {
		t.Errorf("foreign host: %d %s", code, raw)
	}
}

// A model that answers nothing, without any call, is asked once more; if it
// is still silent the person is told so, not that the steps ran out.
func TestChatEmptyAnswer(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	fake := &fakeLLM{}
	srv := b.chatServer(fake.serve(t))
	for _, c := range []struct {
		name    string
		answers []string // "call" is a call of a tool
		want    string
		rounds  int
	}{
		{"asked again", []string{"call", "", "ok"}, "ok", 3},
		{"silent twice", []string{"call", "", ""}, "n'a rien répondu", 3},
		{"silent at once", []string{"", ""}, "n'a rien répondu", 2},
	} {
		fake.requests = nil
		fake.script = func(msgs []map[string]any) (int, string) {
			a := c.answers[len(fake.requests)-1]
			if a == "call" {
				return 200, callTool("c", "list_clusters", ``)
			}
			return 200, say(a)
		}
		code, ans, raw := ask(t, srv, `{"messages":[{"role":"user","content":"x"}],"lang":"fr"}`)
		if code != 200 || !strings.Contains(ans.Reply, c.want) || ans.Rounds != c.rounds || len(fake.requests) != len(c.answers) {
			t.Errorf("%s: %d %s (%d requests)", c.name, code, raw, len(fake.requests))
		}
		// The second request is asked after the first came empty, with a
		// last message from the user.
		if len(fake.requests) >= 2 {
			last := fake.requests[len(fake.requests)-1]["messages"].([]any)
			if m := last[len(last)-1].(map[string]any); m["role"] != "user" {
				t.Errorf("%s: last message %v", c.name, m)
			}
		}
	}
	fake.requests = nil
	fake.script = func(msgs []map[string]any) (int, string) { return 200, say("") }
	if _, ans, raw := ask(t, srv, `{"messages":[{"role":"user","content":"x"}],"lang":"en"}`); !strings.Contains(ans.Reply, "did not answer") {
		t.Errorf("english: %s", raw)
	}
	// Empty on the last round allowed: there was no new asking, the person
	// is not told of one.
	fake.requests = nil
	fake.script = func(msgs []map[string]any) (int, string) {
		if len(fake.requests) < maxRounds {
			return 200, callTool("c", "list_clusters", ``)
		}
		return 200, say("")
	}
	if code, ans, raw := ask(t, srv, `{"messages":[{"role":"user","content":"x"}],"lang":"fr"}`); code != 200 || strings.Contains(ans.Reply, "relance") || !strings.Contains(ans.Reply, "pas pu terminer") || len(fake.requests) != maxRounds {
		t.Errorf("empty on the last round: %d %s (%d requests)", code, raw, len(fake.requests))
	}
}

// A model that words a change of the dashboard without having called a tool is told once that nothing was written;
// its next answer is the one given. Not when it words no change, nor away from the dashboard, nor after a call.
func TestChatDashboardChangeWithoutACall(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	fake := &fakeLLM{}
	srv := b.chatServer(fake.serve(t))
	talk := `{"role":"user","content":"Compose mon tableau"},{"role":"assistant","content":"Fait."},{"role":"user","content":"et une courbe du disque"}`
	for _, c := range []struct {
		name, body string
		answers    []string // "call" is a call of a tool
		want       string
	}{
		{"on the page of the dashboard", `{"messages":[{"role":"user","content":"une courbe du disque"}],"page":"/c/demo/dashboard"}`, []string{"C'est ajouté.", "Rien n'était écrit."}, "Rien n'était écrit."},
		{"on the global dashboard", `{"messages":[{"role":"user","content":"x"}],"page":"/dashboard?x=1"}`, []string{"Block added.", "ok"}, "ok"},
		{"a block said placed", `{"messages":[{"role":"user","content":"le fil des paiements"}],"page":"/c/demo/dashboard"}`, []string{"Le fil des paiements est posé sous les deux blocs.", "ok"}, "ok"},
		{"a size said reached", `{"messages":[{"role":"user","content":"plus grand"}],"page":"/c/demo/dashboard"}`, []string{"Le fil fait maintenant toute la largeur.", "ok"}, "ok"},
		{"a height said reached", `{"messages":[{"role":"user","content":"même hauteur"}],"page":"/c/demo/dashboard"}`, []string{"L'état du cluster passe en hauteur 3, aligné avec le classement.", "ok"}, "ok"},
		{"a size in cells", `{"messages":[{"role":"user","content":"bigger"}],"page":"/dashboard"}`, []string{"The thread is now 12×4.", "ok"}, "ok"},
		{"named in the conversation", `{"messages":[` + talk + `],"page":"/c/demo/topics"}`, []string{"Je l'ai ajoutée.", "ok"}, "ok"},
		{"told once only", `{"messages":[{"role":"user","content":"x"}],"page":"/dashboard"}`, []string{"C'est ajouté.", "C'est ajouté."}, "C'est ajouté."},
		{"no change worded", `{"messages":[{"role":"user","content":"x"}],"page":"/c/demo/dashboard"}`, []string{"Le retard est le nombre de messages à lire."}, "Le retard"},
		{"away from the dashboard", `{"messages":[{"role":"user","content":"x"}],"page":"/c/demo/topics"}`, []string{"KRaft a été ajouté en 2.8."}, "KRaft"},
		{"after a call", `{"messages":[{"role":"user","content":"x"}],"page":"/c/demo/dashboard"}`, []string{"call", "C'est ajouté."}, "C'est ajouté."},
	} {
		fake.requests = nil
		fake.script = func(msgs []map[string]any) (int, string) {
			a := c.answers[len(fake.requests)-1]
			if a == "call" {
				return 200, callTool("c", "list_clusters", ``)
			}
			return 200, say(a)
		}
		code, ans, raw := ask(t, srv, c.body)
		if code != 200 || !strings.HasPrefix(ans.Reply, c.want) || ans.Rounds != len(c.answers) || len(fake.requests) != len(c.answers) {
			t.Errorf("%s: %d %s (%d requests)", c.name, code, raw, len(fake.requests))
			continue
		}
		// Told: the answer of the model, then the instruction, as the last two messages of the second request.
		if len(c.answers) == 2 && c.answers[0] != "call" {
			last := fake.requests[1]["messages"].([]any)
			said, told := last[len(last)-2].(map[string]any), last[len(last)-1].(map[string]any)
			if said["role"] != "assistant" || said["content"] != c.answers[0] || told["role"] != "user" || told["content"] != dashboardNudge {
				t.Errorf("%s: last messages %v, %v", c.name, said, told)
			}
		}
	}
}

func TestChatCallsLeftInTheText(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	fake := &fakeLLM{}
	srv := b.chatServer(fake.serve(t))
	const leaked = "Je regarde d'abord.\n<function=dashboard_read>\n</function>\n</tool_call>"
	for _, c := range []struct {
		name    string
		answers []string
		want    string
		rounds  int
	}{
		{"asked again", []string{leaked, "Voici."}, "Voici.", 2},
		{"once only", []string{leaked, leaked}, "Je regarde", 2},
		{"a tag of another kind", []string{"Le champ <function> est vide."}, "Le champ", 1},
	} {
		fake.requests = nil
		fake.script = func(msgs []map[string]any) (int, string) { return 200, say(c.answers[len(fake.requests)-1]) }
		code, ans, raw := ask(t, srv, `{"messages":[{"role":"user","content":"quels topics ?"}],"page":"/c/demo/topics"}`)
		if code != 200 || !strings.HasPrefix(ans.Reply, c.want) || ans.Rounds != c.rounds {
			t.Errorf("%s: %d %s", c.name, code, raw)
		}
	}
}

func TestChatStreamDashboard(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	block := `{"board":"demo","block":{"form":"indicator","clusters":["demo"],"object":"cluster","selection":{"mode":"names","names":["demo"]},"measure":"cluster_alerts","reduce":"each","window":"now"}}`
	fake := &fakeLLM{}
	var tool, args string
	fake.script = func(msgs []map[string]any) (int, string) {
		if msgs[len(msgs)-1]["role"] == "tool" {
			return 200, say("ok")
		}
		return 200, callTool("c1", tool, args)
	}
	srv := b.chatServer(fake.serve(t))
	for _, c := range []struct {
		tool, args, op string
		scope          string
	}{
		{"dashboard_set_block", block, "set", "demo"},
		{"dashboard_set_block", `{"block":` + block[strings.Index(block, `"block":`)+len(`"block":`):], "set", ""}, // no cluster: the global board
		{"dashboard_undo", `{"board":"demo"}`, "undo", "demo"},
		{"dashboard_set_block", `{"board":"demo","block":{"form":"nope"}}`, "", ""},
		{"list_topics", `{"limit":1}`, "", ""},
	} {
		tool, args = c.tool, c.args
		var step *event
		evs := streamed(t, srv, `{"messages":[{"role":"user","content":"go"}],"stream":true}`)
		for i := range evs {
			if evs[i].Type == "step" {
				step = &evs[i]
			}
		}
		if step == nil {
			t.Fatalf("%s: no step in %+v", c.tool, evs)
		}
		d := step.Dashboard
		if c.op == "" {
			if d != nil {
				t.Errorf("%s: unexpected dashboard %+v", c.tool, d)
			}
			continue
		}
		if !step.Step.OK || d == nil || d.Op != c.op || d.Scope != c.scope || (c.op == "set") != (d.Block != "") {
			t.Errorf("%s: step %+v dashboard %+v", c.tool, step.Step, d)
		}
	}
}

// A date of the summer read in winter keeps its own offset when the zone is named; without a known name, today's offset.
func TestChatLocFollowsTheZone(t *testing.T) {
	summer := time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name, label string
		want        string
	}{
		{"Europe/Paris", "Europe/Paris", "2026-07-01T12:00:00+02:00"},
		{"Local", "Local", "2026-07-01T11:00:00+01:00"},
		{"Nowhere/Atlantis", "Nowhere/Atlantis", "2026-07-01T11:00:00+01:00"},
		{"", "UTC+60 min", "2026-07-01T11:00:00+01:00"},
	} {
		if got := summer.In(requestLoc(c.name, c.label, 60)).Format(time.RFC3339); got != c.want {
			t.Errorf("%q: %s, want %s", c.name, got, c.want)
		}
	}
}
