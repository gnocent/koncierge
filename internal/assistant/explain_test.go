package assistant

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// runOn is run with the address the person looks at and the language of the panel.
func (b *bench) runOn(page, lang, name, args string) (map[string]any, error) {
	env := b.env(operator)
	env.page, env.AnswerLang = page, lang
	out, err := b.cat.Run(context.Background(), env, name, json.RawMessage(args))
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		b.t.Fatal(err)
	}
	return m, nil
}

func TestExplainScreen(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	// The screen looked at, in the language of the panel.
	out, err := b.runOn("/c/demo/flow?view=path", "fr", "explain_screen", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	zones := out["zones"].([]any)
	if out["screen"] != "flow" || out["explanation"] != "flux" || len(zones) < 3 || zones[0].(map[string]any)["zone"] != "resume" || zones[0].(map[string]any)["title"] != "Le résumé" {
		t.Errorf("page: %v", out)
	}
	if z := zones[1].(map[string]any); z["objects"] != "topic" {
		t.Errorf("objects: %v", z)
	}
	// Named, in English by default; the argument lang wins.
	out, err = b.runOn("", "", "explain_screen", `{"screen":"flow"}`)
	if err != nil || out["explanation"] != "flux" || out["zones"].([]any)[0].(map[string]any)["title"] != "The summary" || !strings.Contains(out["how"].(string), "view=path") {
		t.Errorf("named: %v %v", out, err)
	}
	out, _ = b.runOn("", "", "explain_screen", `{"screen":"flow","view":"path","lang":"fr"}`)
	if out["zones"].([]any)[0].(map[string]any)["title"] != "Le résumé" {
		t.Errorf("lang: %v", out)
	}
	// No page and no name: not an error, the screens that are explained.
	out, err = b.runOn("", "", "explain_screen", `{}`)
	if err != nil || len(out["zones"].([]any)) != 0 || !strings.Contains(out["how"].(string), "flow") {
		t.Errorf("no page: %v %v", out, err)
	}
	// A screen with no explanation: no zone, not an error.
	out, err = b.runOn("/c/demo/approvals", "en", "explain_screen", `{}`)
	if err != nil || out["screen"] != "approvals" || len(out["zones"].([]any)) != 0 || !strings.Contains(out["how"].(string), "answer in text") {
		t.Errorf("no explanation: %v %v", out, err)
	}
	if _, err := b.runOn("", "", "explain_screen", `{"screen":"flow","lang":"de"}`); err == nil {
		t.Error("lang de accepted")
	}
}

func TestOpenScreenSteps(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	out := b.run("open_screen", `{"screen":"flow","steps":[{"zone":"resume"},{"zone":"brokers","object":"1","say":"Broker 1 carries most."}]}`)
	if out["link"] != "/c/demo/flow?view=path" {
		t.Errorf("link: %v", out["link"])
	}
	g := out["guide"].(map[string]any)
	steps := g["steps"].([]any)
	if g["explanation"] != "flux" || len(steps) != 2 || steps[1].(map[string]any)["say"] != "Broker 1 carries most." || steps[1].(map[string]any)["object"] != "1" {
		t.Errorf("guide: %v", g)
	}
	// A highlight that is a zone of the registry.
	if out := b.run("open_screen", `{"screen":"flow","highlight":"colonne"}`); out["link"] != "/c/demo/flow?hl=colonne&view=path" || out["guide"] != nil {
		t.Errorf("highlight on a zone: %v", out)
	}
	seven := `{"zone":"resume"},{"zone":"resume"},{"zone":"resume"},{"zone":"resume"},{"zone":"resume"},{"zone":"resume"},{"zone":"resume"}`
	for args, msg := range map[string]string{
		`{"screen":"flow","steps":[{"zone":"nowhere"}]}`:                                         `zone "nowhere" is not one of the screen flow: [resume`,
		`{"screen":"flow","steps":[` + seven + `]}`:                                              "from 1 to 6 steps",
		`{"screen":"flow","steps":[{"say":"x"}]}`:                                                "zone is required",
		`{"screen":"flow","steps":[{"zone":"resume","say":"` + strings.Repeat("é", 241) + `"}]}`: "240 characters",
		`{"screen":"flow","highlight":"resume","steps":[{"zone":"resume"}]}`:                     "does not go with highlight",
		`{"screen":"approvals","steps":[{"zone":"resume"}]}`:                                     "no explanation yet",
		`{"screen":"flow","physical":true,"steps":[{"zone":"resume"}]}`:                          "are on its view with view=path",
	} {
		if _, err := b.try("open_screen", args); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%.60s: %v, want %q", args, err, msg)
		}
	}
	// Outside any cluster: the fleet has its own explanation.
	if out := b.run("open_screen", `{"screen":"clusters","steps":[{"zone":"resume"}]}`); out["guide"] == nil || out["guide"].(map[string]any)["explanation"] != "parc" {
		t.Errorf("clusters: %v", out)
	}
}

// The guide of an answer is that of the last screen opened, and a screen opened later without steps clears it.
func TestChatGuide(t *testing.T) {
	for _, c := range []struct {
		calls     []string
		wantGuide bool
		navigate  string
	}{
		{[]string{`{"screen":"flow","steps":[{"zone":"resume"}]}`}, true, "/c/demo/flow?view=path"},
		{[]string{`{"screen":"flow","steps":[{"zone":"resume"}]}`, `{"screen":"topics"}`}, false, "/c/demo/org"},
		{[]string{`{"screen":"flow","steps":[{"zone":"resume"}]}`, `{"screen":"flow","steps":[{"zone":"nowhere"}]}`}, true, "/c/demo/flow?view=path"},
	} {
		b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
		b.collect(4)
		fake := &fakeLLM{}
		fake.script = func(msgs []map[string]any) (int, string) {
			done := 0
			for _, m := range msgs {
				if m["role"] == "tool" {
					done++
				}
			}
			if done < len(c.calls) {
				return 200, callTool("o", "open_screen", c.calls[done])
			}
			return 200, say("Here it is.")
		}
		code, ans, raw := ask(t, b.chatServer(fake.serve(t)), `{"messages":[{"role":"user","content":"explain"}],"lang":"en"}`)
		if code != 200 || (ans.Guide != nil) != c.wantGuide || !strings.HasPrefix(ans.Navigate, strings.Split(c.navigate, "?")[0]) {
			t.Errorf("%v: %d guide %v navigate %q\n%s", c.calls, code, ans.Guide, ans.Navigate, raw)
		}
	}
}

// Every screen with an explanation opens with steps, or with a zone as highlight, on the screen that the explanation is for.
func TestOpenScreenStepsOnEveryExplainedScreen(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	// The object that the screens of an object ask for: the topic, the consumer group and the broker of the bench.
	objects := map[string]string{"messages": `"topic":"orders",`, "topic": `"topic":"orders",`, "group": `"group":"billing",`, "broker": `"broker":"1",`}
	for _, e := range explanations {
		var name string
		for _, l := range treeLines {
			if l.ID == e.Ecran {
				name = l.screenName()
			}
		}
		// A zone that this explanation alone has, so that the choice is not a tie; else the first.
		zone := e.Zones[0].Ancre
		for _, z := range e.Zones {
			if !slices.ContainsFunc(explanationsOf(e.Ecran), func(o aideExplanation) bool { return o.ID != e.ID && hasZones(o, []string{z.Ancre}) }) {
				zone = z.Ancre
				break
			}
		}
		out, err := b.try("open_screen", `{"screen":"`+name+`",`+objects[name]+`"steps":[{"zone":"`+zone+`"}]}`)
		if err != nil {
			t.Errorf("%s: steps: %v", e.ID, err)
			continue
		}
		link := out["link"].(string)
		line, lq, ok := treeLineOfPage(link)
		if g, _ := out["guide"].(map[string]any); g == nil || g["explanation"] != e.ID || !ok || line.ID != e.Ecran || quandMet(e.Quand, lq) < 0 {
			t.Errorf("%s: guide %v on %v", e.ID, out["guide"], link)
		}
		out, err = b.try("open_screen", `{"screen":"`+name+`",`+objects[name]+`"highlight":"`+zone+`"}`)
		if err != nil || !strings.Contains(out["link"].(string), "hl="+zone) {
			t.Errorf("%s: highlight: %v %v", e.ID, out, err)
		}
	}
	// What the lists and the fleet refused before still is.
	for args, msg := range map[string]string{
		`{"screen":"topics","highlight":"flow"}`:                       "not an argument of the list topics",
		`{"screen":"groups","highlight":"map"}`:                        "not an argument of the list groups",
		`{"screen":"clusters","highlight":"map"}`:                      "does not go with",
		`{"screen":"topics","as":"table","steps":[{"zone":"resume"}]}`: "as=table",
	} {
		if _, err := b.try("open_screen", args); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: %v, want %q", args, err, msg)
		}
	}
	// A view of the same name that is another screen has not the zones of the explanation.
	if _, err := b.try("open_screen", `{"screen":"overview","map":"spread","steps":[{"zone":"resume"}]}`); err == nil || !strings.Contains(err.Error(), "another screen") {
		t.Errorf("spread: %v", err)
	}
}

// A screen explained under another view is explained all the same, with how to open that view.
func TestExplainScreenOfAnotherView(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	for _, c := range []struct{ page, args string }{
		{"/c/demo/alerts", `{"screen":"topics","view":"map"}`},
		{"/c/demo/flow?view=physical", `{}`}, // by broker: not explained yet (by family and by topic are)
	} {
		out, err := b.runOn(c.page, "en", "explain_screen", c.args)
		if err != nil || len(out["zones"].([]any)) == 0 || out["explanation"] == nil {
			t.Errorf("%s %s: %v %v", c.page, c.args, out, err)
			continue
		}
		if !strings.Contains(out["how"].(string), "open_screen adds it itself") {
			t.Errorf("%s: how: %v", c.page, out["how"])
		}
	}
}

// Several explanations for one screen: the zones decide, then the page looked at, then the default address.
func TestSeveralExplanationsOfOneScreen(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	guideOf := func(page, args string) (string, error) {
		env := b.env(operator)
		env.page = page
		raw, err := b.cat.Run(context.Background(), env, "open_screen", json.RawMessage(args))
		if err != nil {
			return "", err
		}
		g := guideOf(raw)
		if g == nil {
			return "", nil
		}
		return g.Explanation, nil
	}
	for _, c := range []struct{ page, args, want string }{
		{"", `{"screen":"flow","steps":[{"zone":"resume"}]}`, "flux"},                                 // default address
		{"/c/demo/flow?level=topics", `{"screen":"flow","steps":[{"zone":"resume"}]}`, "flux-topics"}, // the page looked at
		{"/c/demo/flow?view=path", `{"screen":"flow","steps":[{"zone":"resume"}]}`, "flux"},
		{"/c/demo/alerts", `{"screen":"flow","steps":[{"zone":"resume"}]}`, "flux"},             // another screen: default
		{"/c/demo/flow?level=topics", `{"screen":"flow","steps":[{"zone":"brokers"}]}`, "flux"}, // the zones decide
		{"", `{"screen":"flow","steps":[{"zone":"groupes"}]}`, "flux-topics"},
		{"/c/demo/org?tab=families", `{"screen":"families","steps":[{"zone":"familles"}]}`, "familles"},
	} {
		if got, err := guideOf(c.page, c.args); err != nil || got != c.want {
			t.Errorf("%s %s: %q %v, want %s", c.page, c.args, got, err, c.want)
		}
	}
	// The refusal names the zones of each explanation, with its view.
	_, err := guideOf("", `{"screen":"flow","steps":[{"zone":"nowhere"}]}`)
	if err == nil || !strings.Contains(err.Error(), "view=path") || !strings.Contains(err.Error(), "view left out") {
		t.Errorf("refusal: %v", err)
	}
	// Explained without being looked at: the same choice, and the other views said.
	out, err := b.runOn("", "en", "explain_screen", `{"screen":"flow"}`)
	if err != nil || out["explanation"] != "flux" || !strings.Contains(out["how"].(string), "Also explained: view=flux-topics (view left out)") {
		t.Errorf("explain: %v %v", out, err)
	}
	out, err = b.runOn("", "en", "explain_screen", `{"screen":"flow","view":"topics"}`)
	if err != nil || out["explanation"] != "flux-topics" {
		t.Errorf("explain view: %v %v", out, err)
	}
}
