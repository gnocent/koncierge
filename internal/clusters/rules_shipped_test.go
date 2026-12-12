package clusters

import (
	"encoding/json"
	"testing"

	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/sim"
	"koncierge/internal/store"
	"time"
)

func storeSilence(cluster, object string, until int64) store.Silence {
	return store.Silence{Cluster: cluster, Object: object, Until: until, Author: "ann", Reason: "test"}
}

type shippedJSON struct {
	Kind         string   `json:"kind"`
	Family       string   `json:"family"`
	Cuttable     bool     `json:"cuttable"`
	DefaultOffIn []string `json:"default_off_in"`
	OffIn        []string `json:"off_in"`
	Active       bool     `json:"active"`
	Excluded     bool     `json:"excluded"`
	State        string   `json:"state"`
	Days         []int    `json:"days"`
}

type rulesAnswer struct {
	Items       []replayItem  `json:"items"`
	Environment string        `json:"environment"`
	CanWrite    bool          `json:"can_write"`
	Shipped     []shippedJSON `json:"shipped"`
}

// The view of the rules of a cluster says its environment and lists the 46 shipped problems with where they are cut,
// whether they are followed here, and 15 days of openings; the rules themselves are as before.
func TestRulesShippedListsTheProblemsOfTheCatalog(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	eng, _ := r.alerting()
	r.reg.SetAlerts(eng)
	r.c.Cfg.Environment = "development"
	eng.SetEnvironments(map[string]string{"demo": "development"})
	eng.SetShipped([]config.ShippedSetting{{Name: "retention_risk", OffIn: []string{"development"}}})
	var out rulesAnswer
	if status := r.get("/api/v1/clusters/demo/rules", &out); status != 200 {
		t.Fatal(status)
	}
	if out.Environment != "development" || len(out.Items) != 1 || out.Items[0].Name != "cpu-hot" {
		t.Errorf("%q %+v", out.Environment, out.Items)
	}
	if len(out.Shipped) != 58 {
		t.Fatalf("%d shipped", len(out.Shipped))
	}
	by := map[string]shippedJSON{}
	for _, s := range out.Shipped {
		by[s.Kind] = s
		if len(s.Days) != 15 || s.Family == "" || s.State == "" {
			t.Errorf("%+v", s)
		}
	}
	if s := by["retention_risk"]; s.Active || !s.Cuttable || len(s.OffIn) != 1 || s.OffIn[0] != "development" || len(s.DefaultOffIn) != 0 {
		t.Errorf("retention_risk: %+v", s)
	}
	if s := by["group_emptied"]; s.Active || len(s.DefaultOffIn) != 7 || len(s.OffIn) != 7 {
		t.Errorf("group_emptied: %+v", s)
	}
	if s := by["machine_lost"]; !s.Active || s.Excluded {
		t.Errorf("machine_lost: %+v", s)
	}
	if s := by["storage_failed"]; s.Cuttable || !s.Active {
		t.Errorf("storage_failed: %+v", s)
	}
}

// The catalog of the editor: every metric of the rules with its scope and unit, whether it keeps a series and may
// be relative; the environments; the shipped problems. It reads no cluster.
func TestRuleCatalogListsTheMetricsTheEnvironmentsAndTheShipped(t *testing.T) {
	r := newRig(t)
	var out struct {
		Metrics []struct {
			Name, Scope, Unit string
			Series, Relative  bool
		}
		Environments []string
		Shipped      []shippedJSON
	}
	if status := r.get("/api/v1/rules/catalog", &out); status != 200 {
		t.Fatal(status)
	}
	by := map[string]struct {
		Name, Scope, Unit string
		Series, Relative  bool
	}{}
	for _, m := range out.Metrics {
		by[m.Name] = m
	}
	if len(out.Metrics) < 30 || by["group.lag_seconds"].Scope != "group" || !by["group.lag_seconds"].Series || !by["group.lag_seconds"].Relative {
		t.Errorf("%d metrics, lag %+v", len(out.Metrics), by["group.lag_seconds"])
	}
	if m := by["host.net_receive_bytes"]; m.Relative || m.Series {
		t.Errorf("a metric that keeps no series: %+v", m)
	}
	if len(out.Environments) != 7 || out.Environments[0] != "production" || out.Environments[6] != "undeclared" || len(out.Shipped) != 58 {
		t.Errorf("%v %d", out.Environments, len(out.Shipped))
	}
}

// With ?group=, the view says what watches the group: the rules that would follow it (by their match), the shipped
// problems about groups, and the silences that hold its alerts back (all the cluster, the group, a kind of group
// problem); nothing of another group.
func TestRulesCoverageOfAGroup(t *testing.T) {
	const yaml = ruleAgentsYAML + `    - {name: late-click, metric: group.lag_seconds, op: ">", value: 600, for: 24h, match: "^click"}
    - {name: late-bill, metric: group.lag_seconds, op: ">", value: 600, for: 24h, match: "^bill"}
    - {name: cpu-again, metric: broker.process_cpu, op: ">", value: 0.9}
`
	r := rigRules(t, yaml)
	ctx := r.ctx
	st := r.server.Store()
	now := r.clk.Now().UnixMilli()
	for _, s := range []struct{ object string }{{""}, {"clickstream"}, {"billing"}, {"stopped_with_lag"}, {"machine_lost"}} {
		if _, err := st.AddSilence(ctx, storeSilence("demo", s.object, now+3_600_000)); err != nil {
			t.Fatal(err)
		}
	}
	var out struct {
		Coverage struct {
			Group string
			Rules []struct {
				Name    string
				Crossed bool
			}
			Shipped []struct {
				Kind   string
				Active bool
			}
			Silences []struct {
				Scope, Object string
			}
		}
	}
	if status := r.get("/api/v1/clusters/demo/rules?group=clickstream", &out); status != 200 {
		t.Fatal(status)
	}
	c := out.Coverage
	if c.Group != "clickstream" || len(c.Rules) != 1 || c.Rules[0].Name != "late-click" {
		t.Errorf("rules: %+v", c)
	}
	kinds := map[string]bool{}
	for _, s := range c.Shipped {
		kinds[s.Kind] = true
	}
	for _, k := range []string{"stopped_with_lag", "growing_lag", "retention_risk", "group_stuck", "group_emptied"} {
		if !kinds[k] {
			t.Errorf("shipped about groups lacks %s: %+v", k, c.Shipped)
		}
	}
	if kinds["disk_full"] || kinds["machine_lost"] {
		t.Errorf("a problem that is not about groups: %+v", c.Shipped)
	}
	scopes := map[string]string{}
	for _, s := range c.Silences {
		scopes[s.Scope+"|"+s.Object] = "x"
	}
	if len(c.Silences) != 3 || scopes["cluster|"] == "" || scopes["group|clickstream"] == "" || scopes["kind|stopped_with_lag"] == "" {
		t.Errorf("silences: %+v", c.Silences)
	}
	// Without a group, no coverage.
	var plain map[string]json.RawMessage
	r.get("/api/v1/clusters/demo/rules", &plain)
	if _, has := plain["coverage"]; has {
		t.Error("a coverage without a group")
	}
}

// A shipped problem rings when the engine has an alert open for it, whatever the class of its issue: a retention_risk
// whose deadline is to come is a risk, not a problem, and its alert (an open episode) still makes its card ring.
func TestRulesShippedRingsWithAnOpenAlertOfARisk(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	eng, _ := r.alerting()
	r.reg.SetAlerts(eng)
	st := r.server.Store()
	opened := r.clk.Now().UnixMilli() - 3_600_000
	for _, a := range []store.Alert{
		{Cluster: "demo", ID: "retention_risk", Kind: diag.KindRetentionRisk, Severity: diag.Warn, Items: []string{"g1", "g2"}, Total: 2, Since: opened},
		{Cluster: "demo", ID: "cert_expiring", Kind: diag.KindCertExpiring, Severity: diag.Warn, Items: []string{"c"}, Total: 1, Since: opened},
	} {
		if err := st.PutAlert(r.ctx, a); err != nil {
			t.Fatal(err)
		}
		if _, err := st.EnsureEpisode(r.ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	var out rulesAnswer
	if status := r.get("/api/v1/clusters/demo/rules", &out); status != 200 {
		t.Fatal(status)
	}
	states := map[string]string{}
	for _, s := range out.Shipped {
		states[s.Kind] = s.State
	}
	if states["retention_risk"] != "crossed" || states["cert_expiring"] != "crossed" || states["disk_saturation"] != "calm" {
		t.Errorf("%v", states)
	}
	// the card says what the alert says: its objects and its date
	var raw struct {
		Shipped []struct {
			Kind    string
			Objects int
			Since   int64
		}
	}
	r.get("/api/v1/clusters/demo/rules", &raw)
	for _, s := range raw.Shipped {
		if s.Kind == "retention_risk" && (s.Objects != 2 || s.Since != opened) {
			t.Errorf("%+v", s)
		}
	}
}

// Updating without any setting: group_emptied is cut by default, so it is not even made. Nothing of it in the
// overview of the cluster, whatever the collection saw of the groups; once someone follows it in the environment of
// the cluster, it comes back, and it goes away again when it is cut again.
func TestGroupEmptiedIsNotMadeUntilSomeoneFollowsIt(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    environment: production\n")
	eng, _ := r.alerting()
	r.reg.SetAlerts(eng)
	eng.SetEnvironments(map[string]string{"demo": "production"})
	// batch-nightly has no member and nothing to read; the collection saw one 40 min ago and a commit 50 min ago
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "batch.in", Partitions: 1, RF: 1, Messages: 100}); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "batch-nightly", Topics: []string{"batch.in"}, Behaviour: sim.Stopped, Lag: 0}); err != nil {
		t.Fatal(err)
	}
	at := r.clk.Now()
	if err := r.c.hist.PutLastActivity(r.ctx, []store.Activity{
		{Kind: collector.ActivityGroup, Name: "batch-nightly", What: collector.ActivityMember, At: at.Add(-40 * time.Minute).UnixMilli()},
		{Kind: collector.ActivityGroup, Name: "batch-nightly", What: collector.ActivityCommit, At: at.Add(-50 * time.Minute).UnixMilli()},
	}); err != nil {
		t.Fatal(err)
	}
	r.c.coll = collector.New(r.c.Cfg, r.c.src, r.c.hist, collector.Options{Clock: r.clk})
	r.run(8)
	// emptied is how many groups the diagnosis was given to judge as emptied, and how many group_emptied it makes.
	emptied := func() (read, made int) {
		topo := r.c.coll.Latest().Topology
		in, err := r.c.input(r.ctx, &view{Live: true, At: topo.At, Topology: topo, Snapshot: r.c.coll.Latest()})
		if err != nil {
			t.Fatal(err)
		}
		for _, is := range diag.Issues(in) {
			if is.Kind == diag.KindGroupEmptied {
				made++
			}
		}
		return len(in.Seen), made
	}
	if read, made := emptied(); read != 0 || made != 0 {
		t.Errorf("without any setting: %d groups read, %d group_emptied in the overview", read, made)
	}
	eng.SetShipped([]config.ShippedSetting{{Name: "group_emptied", OffIn: []string{"qualification", "integration", "development", "undeclared"}}})
	if read, _ := emptied(); read != 1 { // the group has one lag, it is stopped_with_lag: the problem itself is for the diag tests
		t.Errorf("followed in production: %d groups read", read)
	}
	eng.SetShipped([]config.ShippedSetting{{Name: "group_emptied", OffIn: []string{"production", "backup", "preproduction", "qualification", "integration", "development", "undeclared"}}})
	if read, made := emptied(); read != 0 || made != 0 {
		t.Errorf("cut everywhere: %d %d", read, made)
	}
}

// A cluster that no longer answers says since when: the date of its last reading; one that answers says nothing.
func TestRulesViewSaysSinceWhenTheClusterIsSilent(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	r.run(2)
	var out struct {
		SilentSince int64 `json:"silent_since"`
	}
	if status := r.get("/api/v1/clusters/demo/rules", &out); status != 200 || out.SilentSince != 0 {
		t.Fatalf("answering: %d %+v", status, out)
	}
	last := r.c.coll.Latest().Topology.At
	r.clk.Advance(time.Minute)
	r.c.health = func() collector.Health {
		return collector.Health{LastTopologyAt: r.clk.Now().UnixMilli(), TopologyError: "dial tcp: refused"}
	}
	if status := r.get("/api/v1/clusters/demo/rules", &out); status != 200 || out.SilentSince != last {
		t.Errorf("silent: %d %+v, last reading %d", status, out, last)
	}
}
