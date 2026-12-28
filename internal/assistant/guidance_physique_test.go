package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// The screen moves takes job, by (past) and view (time, table); the old values are translated as the screen does.
func TestOpenScreenMoves(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	for args, want := range map[string]string{
		`{"screen":"moves"}`:                                    "/c/demo/moves",
		`{"screen":"moves","job":7}`:                            "/c/demo/moves?job=7",
		`{"screen":"moves","by":"past","view":"table"}`:         "/c/demo/moves?by=past&view=table",
		`{"screen":"moves","view":"time"}`:                      "/c/demo/moves?view=time",
		`{"screen":"moves","view":"flow"}`:                      "/c/demo/moves",
		`{"screen":"moves","as":"table"}`:                       "/c/demo/moves?by=past&view=table",
		`{"screen":"moves","job":7,"view":"list"}`:              "/c/demo/moves?job=7&view=table",
		`{"screen":"moves","job":7,"as":"table","view":"list"}`: "/c/demo/moves?by=past&job=7&view=table",
	} {
		if out := b.run("open_screen", args); out["link"] != want {
			t.Errorf("%s: %v, want %s", args, out["link"], want)
		}
	}
	for args, msg := range map[string]string{
		`{"screen":"moves","job":0}`:        "job must be",
		`{"screen":"moves","job":"x"}`:      "job must be",
		`{"screen":"moves","as":"list"}`:    "as of the screen moves must be table",
		`{"screen":"moves","view":"racks"}`: "view of the screen moves must be",
		`{"screen":"moves","by":"topic"}`:   "by of the screen moves must be past",
	} {
		_, err := b.cat.Run(context.Background(), b.env(operator), "open_screen", json.RawMessage(args))
		if err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: %v, want %q", args, err, msg)
		}
	}
}

// The screen compare takes from and to (dates), by (topic) and view (table); the drawing is the default.
func TestOpenScreenCompare(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	for args, want := range map[string]string{
		`{"screen":"compare"}`:                                                    "/c/demo/compare",
		`{"screen":"compare","view":"flux"}`:                                      "/c/demo/compare",
		`{"screen":"compare","view":"racks","by":"topic"}`:                        "/c/demo/compare?by=topic",
		`{"screen":"compare","from":"1000","to":"2000","view":"table"}`:           "/c/demo/compare?from=1000&to=2000&view=table",
		`{"screen":"compare","from":"2026-12-01T10:00:00Z","to":"1796119201000"}`: "/c/demo/compare?from=1796119200000&to=1796119201000",
	} {
		if out := b.run("open_screen", args); out["link"] != want {
			t.Errorf("%s: %v, want %s", args, out["link"], want)
		}
	}
	for args, msg := range map[string]string{
		`{"screen":"compare","view":"list"}`:             "view of the screen compare must be",
		`{"screen":"compare","by":"past"}`:               "by of the screen compare must be",
		`{"screen":"compare","from":"zzz"}`:              "from: expected a date",
		`{"screen":"compare","from":"2000","to":"1000"}`: "from must precede to",
	} {
		_, err := b.cat.Run(context.Background(), b.env(operator), "open_screen", json.RawMessage(args))
		if err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: %v, want %q", args, err, msg)
		}
	}
}
