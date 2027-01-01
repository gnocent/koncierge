package clusters

import (
	"context"
	"errors"
	"io"
	"koncierge/internal/source"
	"koncierge/internal/store"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// topologyDown is a source whose topology cannot be read.
type topologyDown struct{ source.Source }

func (topologyDown) Topology(context.Context) (*source.Topology, error) {
	return nil, errors.New("metadata: nobody answers")
}

func TestMetricsToken(t *testing.T) {
	get := func(r *rig, auth string) (int, string) {
		req, _ := http.NewRequest("GET", r.http.URL+"/metrics", nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode, resp.Header.Get("WWW-Authenticate")
	}
	const yaml = "clusters:\n  - id: demo\n    sim: small\n"
	r, _ := exportRig(t, yaml)
	if code, _ := get(r, ""); code != http.StatusOK {
		t.Errorf("no token configured: %d", code)
	}
	r, reg := exportRig(t, yaml)
	reg.SetMetricsToken("s3cret")
	for name, auth := range map[string]string{"none": "", "wrong": "Bearer nope", "no scheme": "s3cret", "basic": "Basic s3cret", "lower wrong": "bearer nope"} {
		if code, www := get(r, auth); code != http.StatusUnauthorized || www != "Bearer" {
			t.Errorf("%s: %d %q", name, code, www)
		}
	}
	for _, auth := range []string{"Bearer s3cret", "bearer s3cret", "BEARER s3cret"} {
		if code, _ := get(r, auth); code != http.StatusOK {
			t.Errorf("right token (%q): %d", auth, code)
		}
	}
	if !(&handlers{reg: reg}).metricsKafka() || (&handlers{reg: New(nil)}).metricsKafka() {
		t.Error("metricsKafka must follow the token")
	}
}

// With a token, /metrics says the counts of the memo of a cluster that is read, and nothing of one that is not; without
// a token, the series are the same as before.
func TestMetricsKafka(t *testing.T) {
	const yaml = "clusters:\n  - id: demo\n    sim: small\n"
	body := func(r *rig, auth string) string {
		req, _ := http.NewRequest("GET", r.http.URL+"/metrics", nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	names := func(text string) []string {
		var out []string
		for _, l := range strings.Split(text, "\n") {
			if l != "" && !strings.HasPrefix(l, "#") {
				out = append(out, strings.Fields(l)[0])
			}
		}
		slices.Sort(out)
		return out
	}
	kafka := func(text string) string {
		var out []string
		for _, l := range strings.Split(text, "\n") {
			if strings.HasPrefix(l, "koncierge_cluster_issues") || strings.HasPrefix(l, "koncierge_cluster_partitions") || strings.HasPrefix(l, "koncierge_alerts_open_by_severity") {
				out = append(out, l)
			}
		}
		return strings.Join(out, "\n")
	}
	memo := &fleetMemo{State: StateOK, Counts: FleetCounts{Severe: 1, Warn: 2, Info: 3, Upcoming: 4}}
	memo.Totals.Offline, memo.Totals.UnderReplicated, memo.Totals.UnderMinISR = 5, 6, 7

	// No token: the same series, whatever the memo says.
	r, _ := exportRig(t, yaml)
	r.run(1)
	without := body(r, "")
	r.c.fleet.Store(memo)
	if got := body(r, ""); !slices.Equal(names(got), names(without)) || kafka(got) != "" {
		t.Errorf("without a token, the series changed: %q", kafka(got))
	}

	// A token, a cluster that is read.
	r, reg := exportRig(t, yaml)
	reg.SetMetricsToken("s3cret")
	r.run(1)
	if err := r.server.Store().PutAlert(r.ctx, store.Alert{Cluster: "demo", ID: "a", Kind: "k", Severity: "warn", Since: 1}); err != nil {
		t.Fatal(err)
	}
	r.c.fleet.Store(nil)
	if got := kafka(body(r, "Bearer s3cret")); got != "" {
		t.Errorf("before the first pass: %q", got)
	}
	r.c.fleet.Store(memo)
	got := body(r, "Bearer s3cret")
	for _, want := range []string{
		`koncierge_cluster_issues{cluster="demo",level="severe"} 1`, `koncierge_cluster_issues{cluster="demo",level="warn"} 2`,
		`koncierge_cluster_issues{cluster="demo",level="info"} 3`, `koncierge_cluster_issues{cluster="demo",level="upcoming"} 4`,
		`koncierge_cluster_partitions{cluster="demo",state="offline"} 5`, `koncierge_cluster_partitions{cluster="demo",state="under_replicated"} 6`,
		`koncierge_cluster_partitions{cluster="demo",state="under_min_isr"} 7`,
		`koncierge_alerts_open_by_severity{cluster="demo",severity="warn"} 1`, `koncierge_alerts_open_by_severity{cluster="demo",severity="severe"} 0`,
		"# TYPE koncierge_cluster_issues gauge", "# TYPE koncierge_cluster_partitions gauge", "# TYPE koncierge_alerts_open_by_severity gauge",
	} {
		if !strings.Contains(got, want+"\n") && !strings.Contains(got, want) {
			t.Errorf("missing %q", want)
		}
	}
	// The same names as without a token, plus the three families.
	if extra := len(names(got)) - len(names(without)); extra != 4+3+3 {
		t.Errorf("series added: %d", extra)
	}
	// A cluster not read: a memo that is not ok, or a failed reading, publishes none.
	r.c.fleet.Store(&fleetMemo{State: StateUnreachable, Totals: memo.Totals})
	if got := kafka(body(r, "Bearer s3cret")); got != "" {
		t.Errorf("cluster not read: %q", got)
	}
	// A failed reading with a memo that is still ok publishes none either.
	r.c.fleet.Store(memo)
	if got := kafka(body(r, "Bearer s3cret")); got == "" {
		t.Fatal("the memo ok of a cluster that is read must publish")
	}
	r.c.coll.SetSource(topologyDown{r.c.src})
	r.c.coll.CollectTopology(r.ctx)
	if r.c.coll.Health().LastTopologyOK {
		t.Fatal("the failing topology is not seen")
	}
	if got := kafka(body(r, "Bearer s3cret")); got != "" {
		t.Errorf("topology failing, memo ok: %q", got)
	}
}
