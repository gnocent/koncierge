package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// The screen versions takes as=table; the drawing is the default, and the views of before are translated as the screen does.
func TestOpenScreenVersions(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	for args, want := range map[string]string{
		`{"screen":"versions"}`:                  "/c/demo/versions",
		`{"screen":"versions","view":"history"}`: "/c/demo/versions",
		`{"screen":"versions","view":"table"}`:   "/c/demo/versions?as=table",
		`{"screen":"versions","as":"table"}`:     "/c/demo/versions?as=table",
	} {
		if out := b.run("open_screen", args); out["link"] != want {
			t.Errorf("%s: %v, want %s", args, out["link"], want)
		}
	}
	for args, msg := range map[string]string{
		`{"screen":"versions","view":"map"}`:  "view of the screen versions must be",
		`{"screen":"versions","view":"list"}`: "view of the screen versions must be",
		`{"screen":"versions","as":"list"}`:   "as of the screen versions must be table",
	} {
		_, err := b.cat.Run(context.Background(), b.env(operator), "open_screen", json.RawMessage(args))
		if err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: %v, want %q", args, err, msg)
		}
	}
}
