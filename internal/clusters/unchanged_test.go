package clusters

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// goldenAPI holds the answers that the API gave, before the metrics of the agents, for a
// simulated cluster with a script of incidents and none of the new sections. They were
// written by the same test run on the tree of the commit that came before the agents
// (KC_UPDATE_GOLDEN=1 writes them again, which must not be done to make a change pass:
// a difference here is a cluster that behaves differently without its new sections).
const goldenAPI = "testdata/api-without-sections.txt"

func (r *rig) raw(path string) (int, string) {
	r.t.Helper()
	resp, err := http.Get(r.http.URL + path)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		r.t.Fatal(err)
	}
	return resp.StatusCode, string(b)
}

// Without the sections of the agents, a cluster answers as it did: same routes, same bodies,
// down to the byte. Its problems are not touched by the agents, its map is not, nor the figures
// of its brokers.
func TestWithoutTheSectionsTheAPIDoesNotChange(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: demo\n")
	r.run(120) // thirty minutes: the machine kafka-b is lost and comes back in the script
	// The usual values are read in the background, started by the first answer that needs them: on a slow
	// machine (or under -race) the lists would answer before the pass is over. Read it first, as a server
	// that has been running for a while would have.
	r.c.usualPassNow()
	r.c.bgWG.Wait()
	// The levels live are those of the last cycle of the alerts (none, the objects are mute): as in a server that runs, one has run.
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	from, to := t0.UnixMilli(), r.clk.Now().UnixMilli()
	mid := t0.Add(5 * time.Minute).UnixMilli()
	paths := []string{
		"/api/v1/clusters",
		"/api/v1/clusters/demo/summary",
		"/api/v1/clusters/demo/issues",
		"/api/v1/clusters/demo/map",
		"/api/v1/clusters/demo/brokers",
		"/api/v1/clusters/demo/brokers/1",
		"/api/v1/clusters/demo/brokers/5",
		"/api/v1/clusters/demo/exposure",
		"/api/v1/clusters/demo/topics",
		"/api/v1/clusters/demo/topics/clickstream",
		"/api/v1/clusters/demo/groups",
		"/api/v1/clusters/demo/groups/clickstream-agg",
		"/api/v1/clusters/demo/events?limit=60",
		"/api/v1/clusters/demo/timeline?buckets=24",
		"/api/v1/clusters/demo/flow",
		"/api/v1/clusters/demo/families",
		fmt.Sprintf("/api/v1/clusters/demo/curve?kind=broker_disk&key=1&from=%d&to=%d", from, to),
		fmt.Sprintf("/api/v1/clusters/demo/curve?kind=topic_end&key=clickstream&from=%d&to=%d", from, to),
		fmt.Sprintf("/api/v1/clusters/demo/issues?at=%d", mid),
		fmt.Sprintf("/api/v1/clusters/demo/map?at=%d", mid),
		fmt.Sprintf("/api/v1/clusters/demo/brokers/5?at=%d", mid),
	}
	var out strings.Builder
	for _, p := range paths {
		status, body := r.raw(p)
		fmt.Fprintf(&out, "== GET %s -> %d\n%s\n", strings.ReplaceAll(strings.ReplaceAll(p, fmt.Sprint(from), "FROM"), fmt.Sprint(to), "TO"), status, body)
	}
	got := out.String()
	if os.Getenv("KC_UPDATE_GOLDEN") != "" {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(goldenAPI, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(goldenAPI)
	if err != nil {
		t.Fatal(err)
	}
	if got == string(want) {
		return
	}
	// Say which route differs and where, not the whole body.
	gotParts, wantParts := strings.Split(got, "== GET "), strings.Split(string(want), "== GET ")
	if len(gotParts) != len(wantParts) {
		t.Fatalf("%d answers, %d expected", len(gotParts)-1, len(wantParts)-1)
	}
	for i := range gotParts {
		if gotParts[i] == wantParts[i] {
			continue
		}
		g, w := gotParts[i], wantParts[i]
		k := 0
		for k < len(g) && k < len(w) && g[k] == w[k] {
			k++
		}
		t.Errorf("%s differs at byte %d:\n got  ...%s\n want ...%s", strings.SplitN(g, "\n", 2)[0], k, excerpt(g, k), excerpt(w, k))
	}
}

func excerpt(s string, at int) string {
	lo, hi := max(at-60, 0), min(at+120, len(s))
	return s[lo:hi]
}
