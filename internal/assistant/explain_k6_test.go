package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/diag"
)

// A name with a / in it is one segment, and the reading of a topic by a group is the screen of the group.
func TestTreeLineOfPageSegments(t *testing.T) {
	for _, c := range []struct{ page, id, topic string }{
		{"/c/demo/t/a%2Fb", "topic", ""},
		{"/c/demo/g/a%2Fb/t/c%2Fd", "groupe", "c/d"},
		{"/c/demo/g/billing/t/orders?view=topics", "groupe", "orders"},
		{"/c/demo/g/billing", "groupe", ""},
	} {
		line, q, ok := treeLineOfPage(c.page)
		if !ok || line.ID != c.id || q.Get("topic") != c.topic {
			t.Errorf("%s: %q %v topic %q, want %s", c.page, line.ID, ok, q.Get("topic"), c.id)
		}
	}
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	out, err := b.runOn("/c/demo/g/billing/t/orders?view=topics", "en", "explain_screen", `{}`)
	if err != nil || out["screen"] != "group" || out["explanation"] != "groupe-retard" {
		t.Errorf("crossing: %v %v", out, err)
	}
}

// A presentation that replaces the drawing has not its zones: steps and a highlight on a zone are refused, saying what to leave out.
func TestStepsRefusedOnAnotherPresentation(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	for _, c := range []struct{ args, want string }{
		{`{"screen":"flow","as":"table","steps":[{"zone":"resume"}]}`, "steps does not go with as=table"},
		{`{"screen":"flow","as":"table","highlight":"resume"}`, "highlight does not go with as=table"},
		{`{"screen":"events","as":"list","steps":[{"zone":"resume"}]}`, "as=list"},
		{`{"screen":"connect","as":"workers","steps":[{"zone":"source"}]}`, "as=workers"},
		{`{"screen":"connect","as":"workers","highlight":"cible"}`, "highlight does not go with as=workers"},
	} {
		if _, err := b.try("open_screen", c.args); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.args, err, c.want)
		}
	}
}

func TestExplainViewForms(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	out, _ := b.runOn("", "en", "explain_screen", `{"screen":"flow"}`)
	if !strings.Contains(out["how"].(string), "view=flux-topics (") {
		t.Errorf("how: %v", out["how"])
	}
	for _, v := range []string{"flux-topics", "topics", "level=topics"} {
		out, err := b.runOn("", "en", "explain_screen", `{"screen":"flow","view":"`+v+`"}`)
		if err != nil || out["explanation"] != "flux-topics" || strings.Contains(out["how"].(string), "nknown view") {
			t.Errorf("view %s: %v %v", v, out["explanation"], err)
		}
	}
	out, err := b.runOn("", "en", "explain_screen", `{"screen":"flow","view":"bogus"}`)
	if err != nil || out["explanation"] != "flux" || !strings.Contains(out["how"].(string), "nknown view bogus; known: view=flux (") || !strings.Contains(out["how"].(string), "view=flux-topics") {
		t.Errorf("unknown: %v %v", out, err)
	}
	if strings.Contains(explainHow, "never in seconds") {
		t.Error("explainHow forbids 45 s")
	}
}

func TestDelayInTheLanguageOfTheAnswer(t *testing.T) {
	d := 3 * 86400.0
	fr, en := &exec{env: Env{AnswerLang: "fr"}}, &exec{env: Env{AnswerLang: "en"}}
	pairs := []diag.FlowPair{{Topic: "t", Group: "g", Rate: 1, Delay: &d}}
	nodes := []diag.FlowNode{{ID: "t", Name: "orders"}, {ID: "g", Name: "billing"}}
	if got := couplesOut(fr, pairs, nodes, nil, 5)[0]["delay"]; got != "3 j 0 h" {
		t.Errorf("fr: %v", got)
	}
	if got := couplesOut(en, pairs, nodes, nil, 5)[0]["delay"]; got != "3 d 0 h" {
		t.Errorf("en: %v", got)
	}
}

func TestMessagesZonesNeedATopic(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	for _, z := range []string{"quand", "partitions", "lecteurs"} {
		for _, args := range []string{
			`{"screen":"messages","steps":[{"zone":"` + z + `"}]}`,
			`{"screen":"messages","highlight":"` + z + `"}`,
		} {
			if _, err := b.try("open_screen", args); err == nil || !strings.Contains(err.Error(), "once a topic is chosen") {
				t.Errorf("%s: %v", args, err)
			}
		}
	}
	if _, err := b.try("open_screen", `{"screen":"messages","topic":"orders","steps":[{"zone":"quand"}]}`); err != nil {
		t.Errorf("with a topic: %v", err)
	}
	if _, err := b.try("open_screen", `{"screen":"messages","steps":[{"zone":"phrase"}]}`); err != nil {
		t.Errorf("phrase: %v", err)
	}
}

func TestEmptyStepsAreAbsent(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	out, err := b.try("open_screen", `{"screen":"flow","steps":[],"highlight":""}`)
	if err != nil || out["guide"] != nil {
		t.Errorf("empty: %v %v", out, err)
	}
}

// A voice cut by the person (the request is cancelled) is neither logged as a failure nor answered with a 502.
func TestSpeechCutByThePerson(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	reached := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(reached)
		select {
		case <-r.Context().Done():
		case <-time.After(10 * time.Second):
		}
	}))
	t.Cleanup(slow.Close)
	var logs bytes.Buffer
	srv := api.New(api.Options{Log: slog.New(slog.NewTextHandler(&logs, nil)), Clock: clock.NewManual(t0), Store: b.st})
	h := serveSpeech(srv, config.AssistantSpeech{URL: slow.URL + "/v1", Model: "m", Voice: "v"})
	ctx, cancel := context.WithCancel(t.Context())
	r := httptest.NewRequest("POST", "/api/v1/assistant/speech", strings.NewReader(`{"text":"Bonjour."}`)).WithContext(ctx)
	go func() { <-reached; cancel() }()
	w := httptest.NewRecorder()
	h(w, r)
	if w.Code == http.StatusBadGateway || strings.Contains(logs.String(), "voice failed") || w.Body.Len() != 0 {
		t.Errorf("cut: %d %q log %q", w.Code, w.Body, logs.String())
	}
}

// The guide on what the person has in front of them keeps what they were looking at: the level, the filter, the date, not the table.
func TestAGuideKeepsWhatIsLookedAt(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	link := func(page, args string) url.Values {
		t.Helper()
		env := b.env(operator)
		env.page = page
		raw, err := b.cat.Run(context.Background(), env, "open_screen", json.RawMessage(args))
		if err != nil {
			t.Fatalf("%s: %v", args, err)
		}
		var out struct {
			Link string `json:"link"`
		}
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(out.Link)
		if err != nil {
			t.Fatal(err)
		}
		return u.Query()
	}
	steps := `"steps":[{"zone":"groupes"}]`
	if q := link("/c/demo/flow?level=topics&topic=orders&hl=groupes&as=table", `{"screen":"flow",`+steps+`}`); q.Get("level") != "topics" || q.Get("topic") != "orders" || q.Has("as") || q.Has("hl") {
		t.Errorf("same view: %v", q)
	}
	if q := link("/c/demo/flow?view=path&topic=orders", `{"screen":"flow",`+steps+`}`); q.Has("topic") || q.Has("view") {
		t.Errorf("another view of the screen: %v", q)
	}
	if q := link("/c/demo/alerts?q=x", `{"screen":"flow",`+steps+`}`); q.Has("q") {
		t.Errorf("another screen: %v", q)
	}
	// The figures of flux-topics are those of the topics: its guide opens that drawing, from anywhere, the families included.
	for _, page := range []string{"/c/demo/alerts", "/c/demo/flow", "/c/demo/flow?view=path", ""} {
		if q := link(page, `{"screen":"flow","steps":[{"zone":"topics","object":"orders"}]}`); q.Get("level") != "topics" || q.Has("view") {
			t.Errorf("from %q: %v", page, q)
		}
	}
	// A filter of the call is not crossed with those of the page; the date is kept.
	if q := link("/c/demo/org?tab=topics&family=a&win=1h", `{"screen":"topics","readers":"none","steps":[{"zone":"topics"}]}`); q.Has("family") || q.Get("win") != "1h" || len(q) < 3 {
		t.Errorf("a filter of its own: %v", q)
	}
	// None of its own: those of the page stay, and the total, counted without them, is not given.
	env := b.env(operator)
	env.page = "/c/demo/org?tab=topics&family=orders"
	raw, err := b.cat.Run(context.Background(), env, "open_screen", json.RawMessage(`{"screen":"topics","steps":[{"zone":"topics"}]}`))
	if err != nil || !strings.Contains(string(raw), "family=orders") || strings.Contains(string(raw), `"total"`) {
		t.Errorf("filters of the page: %s %v", raw, err)
	}
}

// A small model escapes the apostrophes of its sentences: the person reads and hears none of it.
func TestAStepIsReadWithoutItsEscapes(t *testing.T) {
	steps, err := parseSteps(args{"steps": []any{map[string]any{"zone": "resume", "say": `Aucune n\'est prise.`}}})
	if err != nil || len(steps) != 1 || steps[0].Say != "Aucune n'est prise." {
		t.Errorf("%+v %v", steps, err)
	}
}
