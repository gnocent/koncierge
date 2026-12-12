package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// The screen versions takes view (history or table; the map is the default).
func TestOpenScreenVersions(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	for args, want := range map[string]string{
		`{"screen":"versions"}`:                  "/c/demo/versions",
		`{"screen":"versions","view":"history"}`: "/c/demo/versions?view=history",
		`{"screen":"versions","view":"table"}`:   "/c/demo/versions?view=table",
	} {
		if out := b.run("open_screen", args); out["link"] != want {
			t.Errorf("%s: %v, want %s", args, out["link"], want)
		}
	}
	for args, msg := range map[string]string{
		`{"screen":"versions","view":"map"}`:  "view of the screen versions must be",
		`{"screen":"versions","view":"list"}`: "view of the screen versions must be",
	} {
		_, err := b.cat.Run(context.Background(), b.env(operator), "open_screen", json.RawMessage(args))
		if err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: %v, want %q", args, err, msg)
		}
	}
}
