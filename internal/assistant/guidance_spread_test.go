package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// The screen spread takes measure and by, written only when given; the two names belong to it alone.
func TestOpenScreenSpread(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	for args, want := range map[string]string{
		`{"screen":"spread"}`:                              "/c/demo/spread",
		`{"screen":"spread","measure":"replicas"}`:         "/c/demo/spread?measure=replicas",
		`{"screen":"spread","by":"rack"}`:                  "/c/demo/spread?by=rack",
		`{"screen":"spread","as":"table"}`:                 "/c/demo/spread?as=table",
		`{"screen":"spread","measure":"disk","by":"rack"}`: "/c/demo/spread?by=rack&measure=disk",
	} {
		if out := b.run("open_screen", args); out["link"] != want {
			t.Errorf("%s: %v, want %s", args, out["link"], want)
		}
	}
	for args, msg := range map[string]string{
		`{"screen":"spread","measure":"lag"}`:    "measure of the screen spread must be",
		`{"screen":"spread","as":"list"}`:        "as of the screen spread must be table",
		`{"screen":"spread","by":"machine"}`:     "by of the screen spread must be",
		`{"screen":"overview","measure":"disk"}`: "measure goes with the screen spread",
		`{"screen":"versions","by":"rack"}`:      "by goes with the screen spread",
	} {
		_, err := b.cat.Run(context.Background(), b.env(operator), "open_screen", json.RawMessage(args))
		if err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: %v, want %q", args, err, msg)
		}
	}
}

// The v33 name still opens the screen: map is not written, layer is not carried.
func TestOpenScreenSpreadAlias(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	for args, want := range map[string]string{
		`{"screen":"overview","map":"spread"}`:                "/c/demo/spread",
		`{"screen":"overview","map":"spread","layer":"disk"}`: "/c/demo/spread",
	} {
		if out := b.run("open_screen", args); out["link"] != want {
			t.Errorf("%s: %v, want %s", args, out["link"], want)
		}
	}
}
