package assistant

import (
	"context"
	"encoding/json"
	"net/url"
	"path"
	"strings"
	"sync"
	"testing"

	"koncierge/internal/auth"
)

// recordingAPI keeps the target of every request that the tools make, and passes it on.
type recordingAPI struct {
	next    Caller
	mu      sync.Mutex
	targets []string
}

func (r *recordingAPI) Call(ctx context.Context, u auth.User, method, target string, body any) (int, []byte, error) {
	r.mu.Lock()
	r.targets = append(r.targets, method+" "+target)
	r.mu.Unlock()
	return r.next.Call(ctx, u, method, target, body)
}

// sampleArgs fills every argument of a tool from its schema: the value given for the strings,
// the first of an enumeration, 1, false, an empty list or object.
func sampleArgs(params map[string]any, text string) json.RawMessage {
	out := map[string]any{}
	props, _ := params["properties"].(map[string]any)
	for name, p := range props {
		spec, _ := p.(map[string]any)
		switch spec["type"] {
		case "string":
			if values, ok := spec["enum"].([]string); ok && len(values) > 0 {
				out[name] = values[0]
			} else {
				out[name] = text
			}
		case "integer", "number":
			out[name] = 1
		case "boolean":
			out[name] = false
		case "array":
			out[name] = []any{}
		case "object":
			out[name] = map[string]any{}
		}
	}
	b, _ := json.Marshal(out)
	return b
}

// No tool of the catalogue reaches the settings, which are for a super administrator at a screen:
// every tool is run for a super administrator, with no argument, with the arguments of its schema
// filled in, and with a path that climbs to the settings in every text, and none of the requests
// that it makes goes there (a path that is only a text of a name, escaped, does not count: the
// route is not reached by it). Nor is the word in any definition of a tool.
func TestNoToolReachesTheSettings(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	b.collect(2)
	spy := &recordingAPI{next: b.srv}
	cat := New(spy)
	super := auth.User{Name: "root", Role: auth.RoleOperator, Super: true}
	tools := cat.Tools()
	if len(tools) < 20 {
		t.Fatalf("only %d tools", len(tools))
	}
	for _, tool := range tools {
		def, _ := json.Marshal(map[string]any{"name": tool.Name, "description": tool.Description, "params": tool.Params})
		// open_screen names the screen of the settings among its screens: it gives a link, and the loop below
		// checks that no request goes there. Only that name is taken out of the search; a phrase that offered to change them still shows.
		lower := strings.ToLower(string(def))
		if tool.Name == "open_screen" {
			lower = strings.ReplaceAll(lower, "settings", "")
		}
		if strings.Contains(lower, "settings") {
			t.Errorf("%s: its definition speaks of the settings: %s", tool.Name, def)
		}
		for _, text := range []string{"demo", "../../settings/whoami", "x/../../../../settings/whoami", "%2e%2e/%2e%2e/settings/whoami"} {
			for _, raw := range []json.RawMessage{nil, sampleArgs(tool.Params, text)} {
				cat.Run(context.Background(), b.env(super), tool.Name, raw) // the answers do not matter
			}
		}
	}
	t.Logf("%d tools, %d requests", len(tools), len(spy.targets))
	if len(spy.targets) < len(tools) {
		t.Fatalf("%d requests for %d tools: the test sees too little", len(spy.targets), len(tools))
	}
	for _, target := range spy.targets {
		method, rest, _ := strings.Cut(target, " ")
		u, err := url.Parse(rest)
		if err != nil {
			t.Errorf("%s: %v", target, err)
			continue
		}
		if strings.HasPrefix(strings.ToLower(path.Clean(u.EscapedPath())), "/api/v1/settings") {
			t.Errorf("a tool reaches the settings: %s %s", method, rest)
		}
	}
	// The same, as the real server sees them: a super administrator's tool run gets nothing there.
	if code, _, _ := b.srv.Call(context.Background(), super, "GET", "/api/v1/settings/whoami", nil); code != 404 {
		t.Errorf("the settings through a call in process: %d", code)
	}
}
