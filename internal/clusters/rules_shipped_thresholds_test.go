package clusters

import (
	"slices"
	"strings"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/rules"
)

const thresholdsYAML = "clusters:\n  - id: demo\n    name: Demo\n    sim: thresholds\n    metrics: {sim: true, source: jolokia}\n    hosts: {sim: true}\n"

// rigShipped is a rig whose rules are what the server starts with: those of the operators and the shipped thresholds, as
// the settings have them.
func rigShipped(t *testing.T, yaml string) (*rig, *config.Config) {
	t.Helper()
	r := rigWith(t, yaml)
	cfg, err := config.Parse([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.reg.SetRules(cfg.Alerts.RuleSpecs()); err != nil {
		t.Fatal(err)
	}
	return r, cfg
}

func issueItems(iss ruleIssue) []string {
	var out []string
	for _, it := range iss.Items {
		out = append(out, it.Name)
	}
	slices.Sort(out)
	return out
}

// The shipped thresholds are followed without any rule of the operators: the brokers that fail and the descriptors that fill
// are problems, the others are not, and a setting changes the threshold in force without a restart, ending the alert of what no longer
// crosses without a message.
func TestShippedThresholdsAreFollowedAndSetHot(t *testing.T) {
	r, cfg := rigShipped(t, thresholdsYAML)
	eng, hook := r.alerting()
	r.reg.SetAlerts(eng)
	for range 7 {
		r.runAgents(1)
		r.observe(eng)
	}
	pf, ok := r.ruleIssueOf("produce_failures")
	if !ok || !slices.Equal(issueItems(pf), []string{"2", "6"}) || pf.Severity != "warn" || pf.ID != "rule_crossed:produce_failures" {
		t.Fatalf("produce_failures: %+v %v", pf, ok)
	}
	if _, ok := r.ruleIssueOf("fetch_failures"); !ok {
		t.Error("fetch_failures: 12 % is over 10 %")
	}
	fd, ok := r.ruleIssueOf("file_descriptors")
	if !ok || !slices.Equal(issueItems(fd), []string{"5", "9"}) || fd.Severity != "severe" {
		t.Fatalf("file_descriptors: %+v %v", fd, ok)
	}
	want := []string{"rule_crossed:fetch_failures:start", "rule_crossed:file_descriptors:start", "rule_crossed:produce_failures:start"}
	if got := strings.Fields(hook.phases()); !slices.Equal(slices.Sorted(slices.Values(got)), want) {
		t.Fatalf("start messages: %v, want %v", got, want)
	}

	// A setting: 30 % for the production, the fetches cut in `development` (the cluster is not declared: unchanged).
	next, err := config.Parse([]byte(thresholdsYAML + "alerts:\n  shipped:\n    - {name: produce_failures, value: 0.3}\n"))
	if err != nil {
		t.Fatal(err)
	}
	_ = cfg
	swap, err := r.reg.PrepareRules(next.Alerts.RuleSpecs())
	if err != nil {
		t.Fatal(err)
	}
	swap()
	r.reg.RetireCutAlerts(r.ctx)
	before := hook.phases()
	for range 8 {
		r.runAgents(1)
		r.observe(eng)
	}
	if _, ok := r.ruleIssueOf("produce_failures"); ok {
		t.Error("25 % is not over 30 %")
	}
	if _, ok := r.ruleIssueOf("file_descriptors"); !ok {
		t.Error("the other thresholds are untouched")
	}
	if after := hook.phases(); after != before {
		t.Errorf("a message after the change of threshold:\n before %s\n after  %s", before, after)
	}
}

// A threshold whose setting changes but that is still crossed keeps its alert and its tracking: no end, no new message.
func TestAShippedThresholdSetAgainButStillCrossedKeepsItsAlert(t *testing.T) {
	r, _ := rigShipped(t, thresholdsYAML)
	eng, hook := r.alerting()
	r.reg.SetAlerts(eng)
	for range 7 {
		r.runAgents(1)
		r.observe(eng)
	}
	before := hook.phases()
	next, err := config.Parse([]byte(thresholdsYAML + "alerts:\n  shipped:\n    - {name: produce_failures, value: 0.2}\n"))
	if err != nil {
		t.Fatal(err)
	}
	swap, err := r.reg.PrepareRules(next.Alerts.RuleSpecs())
	if err != nil {
		t.Fatal(err)
	}
	swap()
	r.reg.RetireCutAlerts(r.ctx)
	for range 8 {
		r.runAgents(1)
		r.observe(eng)
	}
	pf, ok := r.ruleIssueOf("produce_failures")
	if !ok || !slices.Equal(issueItems(pf), []string{"2", "6"}) {
		t.Errorf("25 %% is over 20 %%: %+v %v", pf, ok)
	}
	if after := hook.phases(); after != before {
		t.Errorf("a message after the change of threshold:\n before %s\n after  %s", before, after)
	}
}

// A threshold cut in the environment of the cluster is not followed there, and still is elsewhere.
func TestAShippedThresholdCutInTheEnvironmentIsNotFollowed(t *testing.T) {
	cut := thresholdsYAML + "alerts:\n  shipped:\n    - {name: file_descriptors, off_in: [development]}\n"
	for env, want := range map[string]bool{"development": false, "production": true} {
		r, _ := rigShipped(t, cut)
		r.c.Cfg.Environment = env
		swapCfg, err := config.Parse([]byte(cut))
		if err != nil {
			t.Fatal(err)
		}
		swap, err := r.reg.PrepareRules(swapCfg.Alerts.RuleSpecs())
		if err != nil {
			t.Fatal(err)
		}
		swap()
		eng, _ := r.alerting()
		for range 7 {
			r.runAgents(1)
			r.observe(eng)
		}
		if _, ok := r.ruleIssueOf("file_descriptors"); ok != want {
			t.Errorf("%s: file_descriptors followed = %v", env, ok)
		}
		if _, ok := r.ruleIssueOf("produce_failures"); !ok {
			t.Errorf("%s: produce_failures is cut nowhere", env)
		}
	}
}

type thresholdRoute struct {
	Items   []struct{ Name string } `json:"items"`
	Shipped []struct {
		Kind          string     `json:"kind"`
		Name          string     `json:"name"`
		Value         float64    `json:"value"`
		DefaultValue  float64    `json:"default_value"`
		Active        bool       `json:"active"`
		State         string     `json:"state"`
		Objects       int        `json:"objects"`
		Measured      int        `json:"measured"`
		Brokers       int        `json:"brokers"`
		Replay        *replayOut `json:"replay"`
		ReplayDefault *replayOut `json:"replay_default"`
	} `json:"shipped"`
}

// The route lists the shipped thresholds with the shipped problems, not among the rules that were created: their state, on how
// many brokers they are measured, and the replay of the setting and of the default.
func TestRulesRouteSaysTheShippedThresholds(t *testing.T) {
	r, _ := rigShipped(t, thresholdsYAML+"alerts:\n  shipped:\n    - {name: produce_failures, value: 0.3}\n")
	cfg, _ := config.Parse([]byte(thresholdsYAML + "alerts:\n  shipped:\n    - {name: produce_failures, value: 0.3}\n"))
	swap, err := r.reg.PrepareRules(cfg.Alerts.RuleSpecs())
	if err != nil {
		t.Fatal(err)
	}
	swap()
	for range 7 {
		r.runAgents(1)
		if _, _, err := r.c.liveIssues(r.ctx); err != nil {
			t.Fatal(err)
		}
	}
	var out thresholdRoute
	if status := r.get("/api/v1/clusters/demo/rules", &out); status != 200 {
		t.Fatalf("rules: %d", status)
	}
	if len(out.Items) != 0 {
		t.Errorf("the shipped thresholds are not among the rules that were created: %+v", out.Items)
	}
	got := map[string]int{}
	for i, s := range out.Shipped {
		if s.Kind == "threshold" {
			got[s.Name] = i
		}
	}
	if len(got) != 6 {
		t.Fatalf("%+v", out.Shipped)
	}
	pf, fd := out.Shipped[got["produce_failures"]], out.Shipped[got["file_descriptors"]]
	if pf.Value != 0.3 || pf.DefaultValue != 0.1 || pf.State != "calm" || !pf.Active || pf.Replay == nil || pf.ReplayDefault == nil {
		t.Errorf("produce_failures: %+v", pf)
	}
	if fd.State != "crossed" || fd.Objects != 2 || fd.ReplayDefault != nil {
		t.Errorf("file_descriptors: %+v", fd)
	}
	// 12 brokers; the agent of broker 3 is silent and brokers 7 and 8 have no totals.
	if pf.Brokers != 12 || pf.Measured != 9 || fd.Measured != 11 {
		t.Errorf("measured on %d (production), %d (descriptors) of %d", pf.Measured, fd.Measured, pf.Brokers)
	}
}

// The seuil broker_restarts reads the log of the metadata, not an agent: crossed on `jbod` (the broker 2 came back five times in
// 24 hours), no reading on a cluster whose log is not read (never 0), no series to replay (the reason is `journal`), no reference
// to look back to or to the peers.
func TestShippedBrokerRestartsReadsTheLog(t *testing.T) {
	yaml := "clusters:\n  - id: demo\n    name: Demo\n    sim: jbod\nalerts:\n  shipped:\n    - {name: broker_restarts, for: 1ns}\n"
	r, _ := rigShipped(t, yaml)
	r.run(48)
	for range 2 {
		if _, _, err := r.c.liveIssues(r.ctx); err != nil {
			t.Fatal(err)
		}
	}
	iss, ok := r.ruleIssueOf("broker_restarts")
	if !ok || !slices.Equal(issueItems(iss), []string{"2"}) || iss.Severity != "warn" {
		t.Fatalf("broker_restarts: %+v %v", iss, ok)
	}
	var out thresholdRoute
	if st := r.get("/api/v1/clusters/demo/rules", &out); st != 200 {
		t.Fatalf("rules: %d", st)
	}
	found := false
	for _, s := range out.Shipped {
		if s.Name != "broker_restarts" {
			continue
		}
		found = true
		if s.State != "crossed" || s.Objects != 1 || s.Measured != s.Brokers || s.Brokers == 0 || s.Replay == nil || s.Replay.State != replayUnreplayable || s.Replay.Reason != "journal" {
			t.Errorf("broker_restarts: %+v %+v", s, s.Replay)
		}
	}
	if !found {
		t.Fatal("broker_restarts is not listed")
	}

	// A cluster that declares no controllers and whose source tells no runs: no reading, not even a 0.
	small := newRig(t)
	small.run(6)
	small.c.src = quietSource{small.c.src}
	if v := (&ruleSources{c: small.c, v: &view{Topology: small.c.coll.Latest().Topology}}).restartValues(); len(v) != 0 {
		t.Errorf("not read: %v", v)
	}
}

// A broker in a loop that is missing from the capture keeps its count: the tracker would break it, and the delay of
// the rule (5 minutes shipped) would never be reached.
func TestBrokerRestartsReadsTheBrokersThatCameBackEvenWhenTheCaptureLacksThem(t *testing.T) {
	yaml := "clusters:\n  - id: demo\n    name: Demo\n    sim: jbod\nalerts:\n  shipped:\n    - {name: broker_restarts}\n"
	r, _ := rigShipped(t, yaml)
	r.run(48)
	values, ok := r.c.restartValues(r.c.coll.Latest().Topology.At+1, []int32{1})
	if !ok || values[2] < 1 {
		t.Errorf("the broker 2 came back and is not listed: %v %v", values, ok)
	}
}

func TestBrokerRestartsHasNoSeriesNoReferenceNoPeers(t *testing.T) {
	m, ok := rules.Lookup("broker.restarts_24h")
	if !ok || rules.AllowsVs(m.Name) || rules.AllowsPeers(m) || rules.NoSeriesReason(m.Name) != "journal" {
		t.Fatalf("%+v %v", m, ok)
	}
	if _, ok := replaySpec(&rules.Rule{Def: m}); ok {
		t.Error("a series to replay")
	}
	v := 3.0
	for _, vs := range []string{"1h", "peers"} {
		if _, err := rules.Compile(rules.Spec{Name: "x", Metric: m.Name, Op: ">", Value: &v, Vs: vs}); err == nil {
			t.Errorf("vs %s accepted", vs)
		}
	}
	if rules.NoSeriesReason("host.net_receive_bytes") != "no_series" || rules.NoSeriesReason("broker.process_cpu") != "" {
		t.Error("the other reasons moved")
	}
}

// broker_restarts reads the log, not the agents: the thresholds listed after it still count the brokers that measure their inputs.
func TestShippedThresholdsAfterBrokerRestartsStillCountTheirMeasures(t *testing.T) {
	r, _ := rigShipped(t, thresholdsYAML)
	r.runAgents(3)
	var out thresholdRoute
	if st := r.get("/api/v1/clusters/demo/rules", &out); st != 200 {
		t.Fatalf("rules: %d", st)
	}
	seen := map[string]int{}
	for _, s := range out.Shipped {
		seen[s.Name] = s.Measured
	}
	for _, name := range []string{"slow_writes", "writes_throttled"} {
		if m, ok := seen[name]; !ok || m == 0 {
			t.Errorf("%s: measured %d (listed %v), want more than 0 while the agents give their metrics: %v", name, m, ok, seen)
		}
	}
}
