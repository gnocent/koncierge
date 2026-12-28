package clusters

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"testing"

	"koncierge/internal/alerts"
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
	if len(out.Shipped) != 60 {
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
	if len(out.Environments) != 7 || out.Environments[0] != "production" || out.Environments[6] != "undeclared" || len(out.Shipped) != 60 {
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
	r.c.fleet.Store(&fleetMemo{At: r.c.clk.Now().UnixMilli(), State: StateOK}) // "calm" is only said after a pass of the alerts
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

// A rule made by hand says since when its alert rings for the group, not since when some group crossed the rule.
func TestRulesCoverageSaysSinceWhenARuleRingsForTheGroup(t *testing.T) {
	r := rigRules(t, "clusters:\n  - {id: demo, name: Demo, sim: small}\nalerts:\n  rules:\n"+
		"    - {name: late, metric: group.lag_messages, op: \">\", value: 0}\n"+
		"    - {name: later, metric: group.lag_messages, op: \">\", value: 0}\n")
	r.run(8)
	last := r.c.coll.Latest()
	r.c.ruleIssues(&view{Live: true, At: last.Topology.At, Topology: last.Topology, Snapshot: last}, mustInput(t, r)) // the rules hold what they cross
	st := r.server.Store()
	opened := r.clk.Now().UnixMilli() - 60_000
	var id int64
	for _, a := range []store.Alert{
		{Cluster: "demo", ID: "rule_crossed:late", Kind: diag.KindRuleCrossed, Severity: diag.Warn, Subject: "late", Items: []string{"analytics", "clickstream-agg"}, Total: 2, Since: opened},
		{Cluster: "demo", ID: "rule_crossed:later", Kind: diag.KindRuleCrossed, Severity: diag.Warn, Subject: "later", Items: []string{"analytics"}, Total: 1, Since: opened},
	} {
		if err := st.PutAlert(r.ctx, a); err != nil {
			t.Fatal(err)
		}
		n, err := st.EnsureEpisode(r.ctx, a)
		if err != nil {
			t.Fatal(err)
		}
		if a.Subject == "late" {
			id = n
		}
	}
	var out struct {
		Coverage struct{ Rules []coverRuleOut }
	}
	if status := r.get("/api/v1/clusters/demo/rules?group=clickstream-agg", &out); status != 200 || len(out.Coverage.Rules) != 2 {
		t.Fatalf("%d %+v", status, out)
	}
	for _, rule := range out.Coverage.Rules {
		since, episode := opened, id
		if rule.Name == "later" { // crossed too, but its alert does not name the group yet
			since, episode = 0, 0
		}
		if !rule.Crossed || rule.Since != since || rule.Episode != episode {
			t.Errorf("%+v, want since %d and episode %d", rule, since, episode)
		}
	}
}

// The coverage of a group tells a shipped problem that alerts.exclude leaves out everywhere from one that its
// environment cuts, and says "unknown", not "calm", as long as no pass of the alerts has looked at the cluster.
func TestRulesCoverageTellsExcludedFromCutAndNotEvaluatedFromCalm(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	eng := alerts.New(config.Alerts{Exclude: []string{"growing_lag"}}, r.server.Store(), r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.reg.SetAlerts(eng)
	r.c.Cfg.Environment = "production"
	eng.SetEnvironments(map[string]string{"demo": "production"})
	type card struct {
		Kind, State               string
		Active, Excluded, Crossed bool
	}
	read := func() (general, cover map[string]card) {
		var out struct {
			Shipped  []card
			Coverage struct{ Shipped []card }
		}
		if status := r.get("/api/v1/clusters/demo/rules?group=clickstream", &out); status != 200 {
			t.Fatal(status)
		}
		general, cover = map[string]card{}, map[string]card{}
		for _, s := range out.Shipped {
			general[s.Kind] = s
		}
		for _, s := range out.Coverage.Shipped {
			cover[s.Kind] = s
		}
		return general, cover
	}
	general, cover := read()
	if s := cover["growing_lag"]; s.Active || !s.Excluded {
		t.Errorf("excluded: %+v", s)
	}
	if s := cover["group_emptied"]; s.Active || s.Excluded {
		t.Errorf("cut by its environment: %+v", s)
	}
	if general["stopped_with_lag"].State != "unknown" || cover["stopped_with_lag"].State != "unknown" || cover["stopped_with_lag"].Crossed {
		t.Errorf("before the first pass: %+v %+v", general["stopped_with_lag"], cover["stopped_with_lag"])
	}
	r.c.fleet.Store(&fleetMemo{At: r.c.clk.Now().UnixMilli(), State: StateOK})
	general, cover = read()
	if general["stopped_with_lag"].State != "calm" || cover["stopped_with_lag"].State != "calm" {
		t.Errorf("after a pass: %+v %+v", general["stopped_with_lag"], cover["stopped_with_lag"])
	}
}

// A shipped problem that names a group says since when and in which episode: those of the open alert that names it.
// Nothing when nothing rings, nor when the alert that is open names other groups.
func TestRulesCoverageSaysSinceWhenAShippedProblemRingsForTheGroup(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	st := r.server.Store()
	opened := r.clk.Now().UnixMilli() - 3_600_000
	var ids []int64
	for _, a := range []store.Alert{
		{Cluster: "demo", ID: "retention_risk", Kind: diag.KindRetentionRisk, Severity: diag.Warn, Items: []string{"clickstream"}, Total: 1, Since: opened},
		{Cluster: "demo", ID: "growing_lag", Kind: diag.KindGrowingLag, Severity: diag.Warn, Items: []string{"billing"}, Total: 1, Since: opened},
	} {
		if err := st.PutAlert(r.ctx, a); err != nil {
			t.Fatal(err)
		}
		id, err := st.EnsureEpisode(r.ctx, a)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	r.c.fleet.Store(&fleetMemo{At: r.c.clk.Now().UnixMilli(), State: StateOK, Issues: []FleetIssue{
		{Kind: diag.KindRetentionRisk, Class: ClassRisk, Items: []diag.Item{{Name: "clickstream"}}, Total: 1},
		{Kind: diag.KindStoppedWithLag, Class: ClassProblem, Items: []diag.Item{{Name: "clickstream"}}, Total: 1},
	}})
	var out struct {
		Coverage struct {
			Shipped []map[string]any
		}
	}
	if status := r.get("/api/v1/clusters/demo/rules?group=clickstream", &out); status != 200 {
		t.Fatal(status)
	}
	by := map[string]map[string]any{}
	for _, s := range out.Coverage.Shipped {
		by[s["kind"].(string)] = s
	}
	if s := by["retention_risk"]; s["crossed"] != true || s["since"] != float64(opened) || s["episode"] != float64(ids[0]) {
		t.Errorf("rings, with an open episode: %v", s)
	}
	// it rings and no alert is open yet: the start is not known; and an alert that names another group is not its own
	for _, kind := range []string{"stopped_with_lag", "growing_lag", "group_stuck"} {
		s := by[kind]
		_, since := s["since"]
		_, episode := s["episode"]
		if since || episode {
			t.Errorf("%s: %v", kind, s)
		}
	}
}

// shippedAfter is the shipped problem of a kind, once the last pass of the alerts is the one given.
func shippedAfter(t *testing.T, r *rig, m *fleetMemo, kind string) shippedOut {
	t.Helper()
	if m.At <= 1 {
		m.At = r.c.clk.Now().UnixMilli()
	}
	r.c.fleet.Store(m)
	var out struct {
		Shipped []shippedOut `json:"shipped"`
	}
	if status := r.get("/api/v1/clusters/demo/rules", &out); status != 200 {
		t.Fatalf("rules: %d", status)
	}
	for _, s := range out.Shipped {
		if s.Kind == kind {
			return s
		}
	}
	t.Fatalf("no shipped %s", kind)
	return shippedOut{}
}

func TestAnUnreachableClusterIsUnknown(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	if got := shippedAfter(t, r, &fleetMemo{At: 1, State: "unreachable"}, "broker_lost"); got.State != ruleUnknown {
		t.Errorf("unreachable: %+v", got)
	}
	if got := shippedAfter(t, r, &fleetMemo{At: 1, State: StateOK}, "broker_lost"); got.State != ruleCalm {
		t.Errorf("read: %+v", got)
	}
}

func TestARiskIsNotCalm(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	risk := FleetIssue{Issue: diag.Issue{Kind: "disk_saturation", Total: 2}, Class: ClassRisk}
	got := shippedAfter(t, r, &fleetMemo{At: 1, State: StateOK, Issues: []FleetIssue{risk}}, "disk_saturation")
	if got.State != rulePast || got.Objects != 2 {
		t.Errorf("%+v", got)
	}
}

func TestAReassignmentIsNotCalm(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	move := FleetIssue{Issue: diag.Issue{Kind: "reassignment", Total: 1}, Class: ClassOperation}
	got := shippedAfter(t, r, &fleetMemo{At: 1, State: StateOK, Issues: []FleetIssue{move}}, "reassignment")
	if got.State == ruleCalm || got.State == ruleUnknown || got.Objects != 1 {
		t.Errorf("%+v", got)
	}
}

func TestShippedLimitFollowsTheSettings(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	r.c.diskTarget.Store(70)
	r.c.satDays.Store(0)
	worst := &ruleObjectOut{Name: "1", Value: 0.63}
	item := diag.Item{Name: "2", Measure: &diag.Measure{What: "used", Value: 0.96, Unit: "ratio"}}
	m := &fleetMemo{At: 1, State: StateOK, Worst: map[string]*ruleObjectOut{"disk_full": worst}, Issues: []FleetIssue{
		{Issue: diag.Issue{Kind: "disk_full", Severity: diag.Severe, Items: []diag.Item{item, {Name: "3"}, {Name: "4"}, {Name: "5"}}}},
	}}
	s := shippedAfter(t, r, m, "disk_full")
	if s.Limit == nil || *s.Limit != (ruleLimit{Value: 0.7, Unit: "ratio"}) {
		t.Errorf("limit: %+v", s.Limit)
	}
	if s.Worst == nil || s.Worst.Near == nil || *s.Worst.Near < 0.89 || *s.Worst.Near > 0.91 {
		t.Errorf("worst: %+v", s.Worst)
	}
	if s.Severity != diag.Severe || len(s.Items) != 3 || s.Items[0].Measure == nil || s.Items[0].Measure.Value != 0.96 {
		t.Errorf("items: %q %+v", s.Severity, s.Items)
	}
	if s := shippedAfter(t, r, m, "disk_saturation"); s.Limit != nil || s.Items != nil || s.Severity != "" {
		t.Errorf("turned off, calm: %+v", s)
	}
	r.c.satDays.Store(14)
	if s := shippedAfter(t, r, m, "disk_saturation"); s.Limit == nil || s.Limit.Value != 14*86400 {
		t.Errorf("saturation: %+v", s.Limit)
	}
	var out struct {
		MinDuration int64 `json:"min_duration_ms"`
	}
	eng, _ := r.alerting()
	r.reg.SetAlerts(eng)
	if r.get("/api/v1/clusters/demo/rules", &out); out.MinDuration != (10 * time.Minute).Milliseconds() {
		t.Errorf("min_duration_ms: %d", out.MinDuration)
	}
}

func TestShippedEpisodesOverSevenDays(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	now := r.clk.Now().UnixMilli()
	const day = 24 * 3600 * 1000
	insert := func(id, opened, closed int64) {
		if _, err := r.server.Store().Meta.ExecContext(r.ctx, `INSERT INTO alert_episode(id, cluster, alert, kind, severity, opened_ms, closed_ms) VALUES (?, 'demo', ?, 'broker_lost', 'warn', ?, ?)`,
			id, fmt.Sprint(id), opened, closed); err != nil {
			t.Fatal(err)
		}
	}
	insert(1, now-10*day, now-9*day)
	insert(2, now-8*day, now-6*day)
	insert(3, now-1000, 0)
	got := shippedAfter(t, r, &fleetMemo{At: 1, State: StateOK}, "broker_lost")
	want := []spanOut{{Start: now - 1000}, {Start: now - 8*day, End: now - 6*day}}
	if !slices.Equal(got.Episodes, want) || got.EpisodesTruncated {
		t.Errorf("%+v %v", got.Episodes, got.EpisodesTruncated)
	}
	for i := range int64(store.EpisodesBetweenMost) {
		insert(100+i, now-2000-i, now-1500)
	}
	if got := shippedAfter(t, r, &fleetMemo{At: 1, State: StateOK}, "broker_lost"); !got.EpisodesTruncated {
		t.Error("not said to be cut")
	}
}

// A kind may have one issue by subject: the line counts the objects of all of them.
func TestShippedObjectsCountsEveryIssueOfAKind(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	issue := func(total int) FleetIssue {
		return FleetIssue{Issue: diag.Issue{Kind: "connector_failed", Total: total}, Class: ClassProblem}
	}
	m := &fleetMemo{At: 1, State: StateOK, Issues: []FleetIssue{issue(2), issue(1)}}
	if got := shippedAfter(t, r, m, "connector_failed"); got.Objects != 3 {
		t.Errorf("past: %+v", got)
	}
	a := store.Alert{Cluster: "demo", ID: "connector_failed:a", Kind: "connector_failed", Severity: diag.Warn, Total: 2, Since: r.clk.Now().UnixMilli() - 1000}
	if _, err := r.server.Store().EnsureEpisode(r.ctx, a); err != nil {
		t.Fatal(err)
	}
	if got := shippedAfter(t, r, m, "connector_failed"); got.State != ruleCrossed || got.Objects != 3 {
		t.Errorf("crossed: %+v", got)
	}
}

// No date is given for an alert that a silence holds back; its channels are still said.
func TestHeldHasNoRingsAt(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	eng, _ := r.alerting()
	r.reg.SetAlerts(eng)
	st := r.server.Store()
	now := r.clk.Now().UnixMilli()
	if err := st.PutAlert(r.ctx, store.Alert{Cluster: "demo", ID: "cert_expiring", Kind: diag.KindCertExpiring, Severity: diag.Warn, Items: []string{"c"}, Total: 1, Since: now}); err != nil {
		t.Fatal(err)
	}
	m := &fleetMemo{At: now, State: StateOK, Issues: []FleetIssue{{Issue: diag.Issue{Kind: diag.KindCertExpiring, Severity: diag.Warn, Total: 1}, Class: ClassProblem}}}
	got := shippedAfter(t, r, m, "cert_expiring")
	if got.State != rulePast || got.RingsAt == 0 || !slices.Equal(got.Tells, []string{alerts.ChannelWebhook}) {
		t.Fatalf("waiting: %+v", got)
	}
	set := r.c.rules.Load()
	rule := set.rules[0]
	wait := &ruleStateOut{State: rulePast, RingsAt: now + 1000}
	h := &handlers{reg: r.reg, s: r.server}
	if tells := h.reach(r.c, set, rule, wait, nil); wait.RingsAt == 0 || len(tells) != 1 {
		t.Fatalf("rule waiting: %+v %v", wait, tells)
	}
	silences := []store.Silence{{Cluster: "demo", Until: now + 60_000}}
	if h.reach(r.c, set, rule, wait, silences); wait.RingsAt != 0 {
		t.Errorf("rule silenced: %+v", wait)
	}
	s := storeSilence("demo", "", now+60_000)
	if _, err := st.AddSilence(r.ctx, s); err != nil {
		t.Fatal(err)
	}
	if got := shippedAfter(t, r, m, "cert_expiring"); got.State != rulePast || got.RingsAt != 0 || len(got.Tells) != 1 {
		t.Errorf("silenced: %+v", got)
	}
}

// The fifteen bars are calendar days of the reader: the last one is today since midnight, whatever the hour.
func TestTheBarsOfAShippedProblemAreCalendarDaysOfTheReader(t *testing.T) {
	const day = int64(24 * 3600 * 1000)
	now := time.Date(2026, 12, 25, 23, 30, 0, 0, time.UTC) // 00:30 on the 26th at +60
	if got, want := shippedDaysFrom(now, 0), time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC).UnixMilli(); got != want {
		t.Errorf("UTC: %d, want %d", got, want)
	}
	if got, want := shippedDaysFrom(now, 60), time.Date(2026, 12, 11, 23, 0, 0, 0, time.UTC).UnixMilli(); got != want {
		t.Errorf("+60: %d, want %d", got, want)
	}
	if got, want := shippedDaysFrom(now, -300), time.Date(2026, 12, 11, 5, 0, 0, 0, time.UTC).UnixMilli(); got != want || now.UnixMilli()-got >= shippedDays*day {
		t.Errorf("-300: %d, want %d", got, want)
	}
}
