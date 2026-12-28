package assistant

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

// The addresses of the health of a broker and of a machine and of the history of a broker, the old views translated as
// the screens do.
func TestHealthAddresses(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(2)
	d := b.run("broker_detail", `{"broker":2}`)
	machine, dir := d["machine"].(string), d["log_dirs"].([]any)[0].(map[string]any)["dir"].(string)
	health, history := `{"screen":"broker","broker":2,"tab":"health"`, `{"screen":"broker","broker":2,"tab":"activity"`
	m := `{"screen":"machine","machine":"` + machine + `","pane":"health"`
	for args, want := range map[string]string{
		health + `,"view":"curves"}`:                           "/c/demo/b/2?tab=health&view=curves",
		health + `,"view":"sat"}`:                              "/c/demo/b/2?tab=health&view=curves",
		health + `,"view":"rate"}`:                             "/c/demo/b/2?tab=health&view=curves",
		health + `,"view":"disk"}`:                             "/c/demo/b/2?lu=disk&tab=health",
		health + `,"lu":"replication"}`:                        "/c/demo/b/2?lu=replication&tab=health",
		health + `,"lu":"disk:` + dir + `"}`:                   "/c/demo/b/2?lu=" + url.QueryEscape("disk:"+dir) + "&tab=health",
		m + `,"lu":"io"}`:                                      "/c/demo/m/" + machine + "?lu=io&pane=health",
		m + `,"view":"rate"}`:                                  "/c/demo/m/" + machine + "?pane=health&view=curves",
		m + `,"view":"disk"}`:                                  "/c/demo/m/" + machine + "?pane=health",
		history + `,"lu":"change:x-1","near":true}`:            "/c/demo/b/2?lu=change%3Ax-1&near=1&tab=activity",
		history + `,"show":"isr,stop"}`:                        "/c/demo/b/2?show=stop%2Cisr&tab=activity",
		history + `,"show":"stop,config,moved,isr,disk,note"}`: "/c/demo/b/2?tab=activity",
	} {
		if out := b.run("open_screen", args); out["link"] != want {
			t.Errorf("%s: %v, want %s", args, out["link"], want)
		}
	}
	for _, args := range []string{
		health + `,"lu":"io"}`, health + `,"lu":"disk:/nowhere"}`, m + `,"lu":"leaders"}`, m + `,"view":"repl"}`, history + `,"lu":"cpu"}`,
		history + `,"show":"joined"}`, health + `,"near":true}`, `{"screen":"machine","machine":"` + machine + `","view":"curves"}`,
		`{"screen":"broker","broker":2,"lu":"cpu"}`,
	} {
		_, err := b.cat.Run(context.Background(), b.env(operator), "open_screen", json.RawMessage(args))
		if err == nil || strings.Contains(err.Error(), "not_found") {
			t.Errorf("%s: %v", args, err)
		}
	}
}
