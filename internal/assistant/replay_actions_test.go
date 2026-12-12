package assistant

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// The assistant and the MCP explain the replay of messages and never prepare it:
// no tool takes the kind of an action or names a replay, and the plans they make
// have bodies of their own, none of which is a topic.replay.
func TestNoToolOffersAReplay(t *testing.T) {
	for _, tool := range New(nil).Tools() {
		params, err := json.Marshal(tool.Params)
		if err != nil {
			t.Fatal(err)
		}
		whole := strings.ToLower(tool.Name + " " + tool.Description + " " + string(params))
		// open_screen names the screen of the replays among its screens (a value of its enum, a word of its list): it opens a link
		// and prepares nothing. Only that name is taken out; a phrase that offered to replay still shows.
		// The tool replays reads the jobs of the screen and takes the same exemption: its name, in the plural, and nothing else.
		if tool.Name == "open_screen" || tool.Name == "replays" {
			whole = strings.ReplaceAll(whole, "replays", "")
		}
		if strings.Contains(whole, "replay") {
			t.Errorf("the tool %s offers a replay: %s", tool.Name, whole)
		}
		params = withoutEventKind(t, tool.Name, params)
		if strings.Contains(string(params), `"kind"`) {
			t.Errorf("the tool %s takes a kind of action: %s", tool.Name, params)
		}
	}
	// The exemption is for those two tools only, and the second reads: it is a read tool, its parameters have no kind and no body of action.
	var exempt []string
	for _, tool := range New(nil).Tools() {
		if strings.Contains(strings.ToLower(tool.Name+" "+tool.Description), "replays") {
			exempt = append(exempt, tool.Name)
		}
		if tool.Name != "replays" {
			continue
		}
		props, _ := tool.Params["properties"].(map[string]any)
		for _, bad := range []string{"kind", "body", "plan", "action", "state"} {
			if _, has := props[bad]; has {
				t.Errorf("the tool replays takes %s", bad)
			}
		}
		if !slices.ContainsFunc(readTools(), func(r *Tool) bool { return r.Name == "replays" }) {
			t.Error("the tool replays is not in readTools()")
		}
	}
	for _, name := range exempt {
		if name != "open_screen" && name != "replays" {
			t.Errorf("the tool %s says replays: only open_screen and replays may", name)
		}
	}
	if !slices.Contains(exempt, "replays") {
		t.Error("no tool replays")
	}
	// The bodies of the plans are made in plans.go, from kinds written there.
	b, err := os.ReadFile("plans.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(b)), "replay") {
		t.Error("plans.go makes a replay")
	}
	// The execution of a plan of the assistant does not know the kind either.
	for _, file := range []string{"mcp.go", "tools.go"} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "topic.replay") {
			t.Errorf("%s names topic.replay", file)
		}
	}
}

// open_screen filters the screen of the events by their kind (brokers, topics...), a word of an address: the guards
// against a tool that takes a kind of action read its parameters without that one, when its values are the kinds of
// events and nothing else. Any other kind still shows.
func withoutEventKind(t *testing.T, tool string, params []byte) []byte {
	t.Helper()
	if tool != "open_screen" {
		return params
	}
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(params, &schema); err != nil {
		t.Fatal(err)
	}
	var kind struct {
		Enum []string `json:"enum"`
	}
	raw, ok := schema.Properties["kind"]
	if !ok {
		return params
	}
	if err := json.Unmarshal(raw, &kind); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(kind.Enum, eventKinds) {
		return params
	}
	delete(schema.Properties, "kind")
	out, err := json.Marshal(schema.Properties)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
