package clusters

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/auth"
	"koncierge/internal/config"
)

// rigRules is a rig whose configuration has thresholds (alerts.rules), given to the registry as
// the start of the server does.
func rigRules(t *testing.T, yaml string) *rig {
	t.Helper()
	r := rigWith(t, yaml)
	cfg, err := config.Parse([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.reg.SetRules(cfg.Alerts.Rules); err != nil {
		t.Fatal(err)
	}
	return r
}

// hook is a webhook that keeps what it receives.
type hook struct {
	mu  sync.Mutex
	got []alerts.Notification
}

func (h *hook) phases() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for _, n := range h.got {
		if n.Kind != "rule_crossed" { // the minimal duration of the engine is long, the others wait for it
			continue
		}
		out = append(out, n.ID+":"+n.Phase)
	}
	return strings.Join(out, " ")
}

// alerting follows the problems of the rig with an engine whose minimal duration is long, so that
// a threshold that waits for it is seen at once.
func (r *rig) alerting() (*alerts.Engine, *hook) {
	r.t.Helper()
	h := &hook{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		var n alerts.Notification
		body, _ := io.ReadAll(q.Body)
		if err := json.Unmarshal(body, &n); err != nil {
			r.t.Errorf("payload: %v", err)
		}
		h.mu.Lock()
		h.got = append(h.got, n)
		h.mu.Unlock()
	}))
	r.t.Cleanup(srv.Close)
	eng := alerts.New(config.Alerts{MinDuration: 10 * time.Minute, Webhook: config.AlertWebhook{URL: srv.URL}}, r.server.Store(), r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return eng, h
}

// observe compares the problems with the alerts once, and sends what is due.
func (r *rig) observe(eng *alerts.Engine) {
	r.t.Helper()
	issues, known, err := r.c.liveIssues(r.ctx)
	if err != nil || !known {
		r.t.Fatalf("issues: %v %v", known, err)
	}
	if err := eng.Observe(r.ctx, "demo", issues, known); err != nil {
		r.t.Fatal(err)
	}
	eng.Deliver(context.Background())
}

type ruleIssue struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Severity string `json:"severity"`
	Subject  string `json:"subject"`
	Total    int    `json:"total"`
	Since    int64  `json:"since"`
	Items    []struct {
		Name       string   `json:"name"`
		Reading    *float64 `json:"reading"`
		Unmeasured bool     `json:"unmeasured"`
		MeasuredAt int64    `json:"measured_at"`
	} `json:"items"`
	Focus struct {
		Brokers []int32  `json:"brokers"`
		Groups  []string `json:"groups"`
		Topics  []string `json:"topics"`
	} `json:"focus"`
	Rule *struct {
		Metric string  `json:"metric"`
		Op     string  `json:"op"`
		Value  float64 `json:"value"`
		Unit   string  `json:"unit"`
		For    int64   `json:"for"`
	} `json:"rule"`
}

// ruleIssueOf reads the problem of a rule from the API.
func (r *rig) ruleIssueOf(name string) (ruleIssue, bool) {
	r.t.Helper()
	var out struct {
		Items []ruleIssue `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/issues", &out); status != 200 {
		r.t.Fatalf("issues: %d", status)
	}
	for _, it := range out.Items {
		if it.Kind == "rule_crossed" && it.Subject == name {
			return it, true
		}
	}
	return ruleIssue{}, false
}

const ruleAgentsYAML = agentsYAML + `alerts:
  rules:
    - {name: cpu-hot, metric: broker.process_cpu, op: ">", value: 0.4, for: 5m, severity: severe}
`

// A metric crossed for its duration is a problem, an alert and a webhook; it goes back under the
// threshold, and the alert ends once the same duration is over. The minimal duration of the
// alerts, 10 minutes here, is in neither: the rule has its own.
func TestAThresholdOnABrokerMetricBecomesAnAlertThenEnds(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	eng, hook := r.alerting()
	cycle := func() {
		r.runAgents(1)
		r.observe(eng)
	}
	// Broker 4 uses 51 % of a CPU, its request handler threads being saturated.
	for i := 1; i <= 5; i++ {
		cycle()
		if _, ok := r.ruleIssueOf("cpu-hot"); ok {
			t.Fatalf("a problem after %d minutes of the 5 of the rule", i-1)
		}
	}
	if got := hook.phases(); got != "" {
		t.Fatalf("told before the duration: %s", got)
	}
	cycle()
	iss, ok := r.ruleIssueOf("cpu-hot")
	if !ok {
		t.Fatal("no problem after the 5 minutes")
	}
	if iss.ID != "rule_crossed:cpu-hot" || iss.Severity != "severe" || iss.Total != 1 || len(iss.Items) != 1 || iss.Items[0].Name != "4" ||
		iss.Items[0].Reading == nil || math.Abs(*iss.Items[0].Reading-0.515) > 0.03 || !slices.Equal(iss.Focus.Brokers, []int32{4}) {
		t.Fatalf("%+v", iss)
	}
	if iss.Rule == nil || iss.Rule.Metric != "broker.process_cpu" || iss.Rule.Op != ">" || iss.Rule.Value != 0.4 || iss.Rule.Unit != "ratio" || iss.Rule.For != 300_000 {
		t.Errorf("rule: %+v", iss.Rule)
	}
	if got := hook.phases(); got != "rule_crossed:cpu-hot:start" {
		t.Fatalf("the webhook: %s", got)
	}
	hook.mu.Lock()
	n := hook.got[0]
	hook.mu.Unlock()
	if n.Kind != "rule_crossed" || n.Subject != "cpu-hot" || n.Severity != "severe" || n.Cluster != "demo" || !slices.Equal(n.Items, []string{"4"}) {
		t.Errorf("%+v", n)
	}

	// The threads are free again: the metric falls at once, the problem stays for the duration...
	r.sim.SetSaturated(4, false)
	for i := 0; i < 5; i++ {
		cycle()
	}
	if _, ok := r.ruleIssueOf("cpu-hot"); !ok {
		t.Fatal("the problem is over before the duration under the threshold")
	}
	if got := hook.phases(); got != "rule_crossed:cpu-hot:start" {
		t.Fatalf("over too soon: %s", got)
	}
	// ... and its end is told at once when that duration is over.
	cycle()
	if _, ok := r.ruleIssueOf("cpu-hot"); ok {
		t.Error("still a problem after the duration under the threshold")
	}
	if got := hook.phases(); got != "rule_crossed:cpu-hot:start rule_crossed:cpu-hot:end" {
		t.Fatalf("the webhook: %s", got)
	}
}

// The problem of a rule says since when the rule held, when the first reading was calm; not when the object was over from the first reading.
func TestTheProblemOfARuleSaysSinceWhenItBeganUnlessItWasThereAtTheFirstReading(t *testing.T) {
	over := rigRules(t, ruleAgentsYAML)
	engOver, _ := over.alerting()
	for range 7 {
		over.runAgents(1)
		over.observe(engOver)
	}
	if iss, ok := over.ruleIssueOf("cpu-hot"); !ok || iss.Since != 0 {
		t.Errorf("over from the first reading: %+v %v", iss, ok)
	}

	calm := rigRules(t, ruleAgentsYAML)
	engCalm, _ := calm.alerting()
	calm.sim.SetSaturated(4, false)
	for range 3 {
		calm.runAgents(1)
		calm.observe(engCalm)
	}
	calm.sim.SetSaturated(4, true)
	for range 7 {
		calm.runAgents(1)
		calm.observe(engCalm)
	}
	iss, ok := calm.ruleIssueOf("cpu-hot")
	if !ok || iss.Since == 0 {
		t.Fatalf("calm then over: %+v %v", iss, ok)
	}
	if now := calm.clk.Now().UnixMilli(); iss.Since > now || iss.Since < now-10*60_000 {
		t.Errorf("since %d, now %d", iss.Since, now)
	}
}

// A metric that an agent does not give is never a crossing, and one that stops being given does
// not end the problem: it stays with its last value, said not measured since.
func TestAMetricThatIsNotThereIsNotACrossing(t *testing.T) {
	r := rigRules(t, agentsYAML+`alerts:
  rules:
    - {name: no-cpu, metric: broker.process_cpu, op: "<", value: 10, brokers: [2]}
    - {name: silent, metric: broker.network_idle, op: "<", value: 10, for: 3m, brokers: [3]}
    - {name: all-idle, metric: broker.network_idle, op: "<", value: 10, for: 3m, brokers: [7]}
`)
	r.runEvaluating(8)
	if _, ok := r.ruleIssueOf("no-cpu"); ok {
		t.Error("broker 2 has no CPU metric, and it is under every threshold")
	}
	if _, ok := r.ruleIssueOf("silent"); ok {
		t.Error("broker 3 does not answer")
	}
	iss, ok := r.ruleIssueOf("all-idle")
	if !ok || len(iss.Items) != 1 || iss.Items[0].Name != "7" {
		t.Fatalf("broker 7 answers: %+v", iss)
	}
	// Its agent goes silent: its last value is kept for five minutes, as a value of now; then it is
	// not a measure any more, and nothing says that the object is better: it stays, with the date of that value.
	r.sim.SetAgentSilent(7, true)
	r.runEvaluating(3)
	if _, ok := r.ruleIssueOf("all-idle"); !ok {
		t.Error("an agent that misses a few readings takes the object out")
	}
	r.runEvaluating(9)
	iss, ok = r.ruleIssueOf("all-idle")
	if !ok || len(iss.Items) != 1 || !iss.Items[0].Unmeasured || iss.Items[0].MeasuredAt == 0 || iss.Items[0].Reading == nil {
		t.Fatalf("an agent silent for good: %+v", iss)
	}
}

// A rule of a group looks only at the groups its match finds, by the time they are behind.
func TestAThresholdOnTheDelayOfTheGroupsWithAMatch(t *testing.T) {
	r := rigRules(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\nalerts:\n  rules:\n"+
		"    - {name: click-late, metric: group.lag_seconds, op: \">\", value: 1, match: \"^click\", severity: warn}\n"+
		"    - {name: any-late, metric: group.lag_seconds, op: \">\", value: 1}\n"+
		"    - {name: backlog, metric: group.lag_messages, op: \">=\", value: 300, match: \"^(analytics|payments)\"}\n"+
		"    - {name: nobody, metric: group.lag_messages, op: \">\", value: 0, match: \"^nothing\"}\n")
	r.sampleEvaluating(80)
	click, ok := r.ruleIssueOf("click-late")
	if !ok {
		t.Fatal("clickstream-agg grows and is behind")
	}
	if click.Total != 1 || click.Items[0].Name != "clickstream-agg" || click.Items[0].Reading == nil || *click.Items[0].Reading <= 1 ||
		!slices.Equal(click.Focus.Groups, []string{"clickstream-agg"}) || click.Rule.Unit != "seconds" {
		t.Errorf("%+v", click)
	}
	// Without a match, the groups that are not behind in time are not there either.
	if any, ok := r.ruleIssueOf("any-late"); !ok || any.Total < 1 {
		t.Errorf("%+v", any)
	} else {
		for _, it := range any.Items {
			if it.Reading == nil || *it.Reading <= 1 {
				t.Errorf("%s: %v", it.Name, it.Reading)
			}
		}
	}
	// The messages to read, over the topics of the group; analytics is stopped with 333.
	back, ok := r.ruleIssueOf("backlog")
	if !ok || back.Total != 1 || back.Items[0].Name != "analytics" || back.Items[0].Reading == nil || *back.Items[0].Reading < 300 {
		t.Errorf("%+v", back)
	}
	if _, ok := r.ruleIssueOf("nobody"); ok {
		t.Error("a match that finds no group")
	}
}

// The produced rate and the size of the topics are rules too, and a measure that is old is
// not one.
func TestAThresholdOnTheTopicsAndOnTheOldMeasures(t *testing.T) {
	r := rigRules(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\nalerts:\n  rules:\n"+
		"    - {name: busy-topics, metric: topic.produced, op: \">\", value: 10}\n"+
		"    - {name: big-topics, metric: topic.bytes, op: \">\", value: 1000, match: \"^(orders|payments)$\"}\n")
	r.sampleEvaluating(20)
	busy, ok := r.ruleIssueOf("busy-topics")
	if !ok || busy.Total != 1 || busy.Items[0].Name != "clickstream" || *busy.Items[0].Reading < 40 || !slices.Equal(busy.Focus.Topics, []string{"clickstream"}) {
		t.Errorf("%+v", busy)
	}
	big, ok := r.ruleIssueOf("big-topics")
	if !ok || big.Total != 2 || big.Rule.Unit != "bytes" {
		t.Errorf("%+v", big)
	}
	// Nothing is read any more: after five minutes the measures are old. They are no crossing, but the topics still exist:
	// the objects stay in the problem, not measured, with the value they had.
	r.clk.Advance(6 * time.Minute)
	if again, ok := r.ruleIssueOf("busy-topics"); !ok || again.Total != 1 || *again.Items[0].Reading != *busy.Items[0].Reading {
		t.Errorf("a produced rate of six minutes ago closes the alert: %+v", again)
	}
	if again, ok := r.ruleIssueOf("big-topics"); !ok || again.Total != 2 {
		t.Errorf("a size of six minutes ago closes the alert: %+v", again)
	}
}

// The rules of a file that name other clusters, and the ones of other scopes, leave a cluster alone.
func TestARuleOfAnotherClusterIsNotFollowed(t *testing.T) {
	r := rigRules(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n  - id: other\n    name: Other\n    sim: small\nalerts:\n  rules:\n"+
		"    - {name: elsewhere, metric: topic.produced, op: \">\", value: 10, clusters: [other]}\n")
	r.run(20)
	if _, ok := r.ruleIssueOf("elsewhere"); ok {
		t.Error("a rule of the cluster other, on demo")
	}
}

// runEvaluating reads the agents once a minute, n times, and has the rules look at the cluster
// after each: what a rule holds for is dates of the readings of the rules, not of the agents.
func (r *rig) runEvaluating(n int) {
	r.t.Helper()
	for i := 0; i < n; i++ {
		r.runAgents(1)
		r.evaluate()
	}
}

// sampleEvaluating reads the topology and the offsets every 15 s, n times, with the rules looking
// after each.
func (r *rig) sampleEvaluating(n int) {
	r.t.Helper()
	for i := 0; i < n; i++ {
		r.run(1)
		r.evaluate()
	}
}

func (r *rig) evaluate() {
	r.t.Helper()
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		r.t.Fatal(err)
	}
}

// The screens ask which thresholds apply to a cluster, to draw them on its curves: the rules of
// the file that name it, or name no cluster, with their scope; an empty list without any.
func TestTheRulesOfACluster(t *testing.T) {
	r := rigRules(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n  - id: other\n    name: Other\n    sim: small\n  - id: bare\n    name: Bare\n    sim: small\nalerts:\n  rules:\n"+
		"    - {name: everywhere, metric: topic.bytes, op: \">\", value: 1000, for: 5m, match: \"^orders\"}\n"+
		"    - {name: only-demo, metric: broker.network_idle, op: \"<\", value: 0.3, severity: severe, brokers: [1, 3], clusters: [demo]}\n"+
		"    - {name: only-other, metric: group.lag_seconds, op: \">=\", value: 60, clusters: [other]}\n")
	type answer struct {
		Items []ruleOut `json:"items"`
	}
	var demo, other answer
	if status := r.get("/api/v1/clusters/demo/rules", &demo); status != 200 {
		t.Fatalf("status %d", status)
	}
	if len(demo.Items) != 2 {
		t.Fatalf("demo: %+v", demo.Items)
	}
	every, only := demo.Items[0], demo.Items[1]
	if every.Name != "everywhere" || every.Metric != "topic.bytes" || every.Op != ">" || every.Value != 1000 || every.Unit != "bytes" ||
		every.For != 5*60*1000 || every.Severity != "warn" || every.Match != "^orders" || len(every.Brokers) != 0 {
		t.Errorf("%+v", every)
	}
	if only.Name != "only-demo" || only.Severity != "severe" || !slices.Equal(only.Brokers, []int32{1, 3}) || only.Unit != "ratio" || only.Match != "" {
		t.Errorf("%+v", only)
	}
	if r.get("/api/v1/clusters/other/rules", &other); len(other.Items) != 2 || other.Items[0].Name != "everywhere" || other.Items[1].Name != "only-other" {
		t.Errorf("other: %+v", other.Items)
	}
	// A cluster that no rule names has an empty list, not an error and not null.
	status, body := r.rawGet("/api/v1/clusters/bare/rules")
	if status != 200 || !strings.Contains(string(body), `"items":[`) {
		t.Errorf("%d %s", status, body)
	}
	if status := r.get("/api/v1/clusters/nope/rules", nil); status != 404 {
		t.Errorf("a cluster that does not exist: %d", status)
	}
}

// Without any rule in the file, the list is empty.
func TestWithoutRulesTheListIsEmpty(t *testing.T) {
	r := newRig(t)
	// Since the v30 (lot D2) the answer also carries the shipped rules and the environment; the list of the
	// rules written stays an empty array, not null.
	status, body := r.rawGet("/api/v1/clusters/demo/rules")
	if status != 200 || !strings.Contains(string(body), `"items":[]`) {
		t.Errorf("%d %s", status, body)
	}
}

// restart gives the rules to the registry again, as the start of the server does: the trackers,
// in memory, know nothing of what happened before, and the alerts are read from the store.
func (r *rig) restart(eng *alerts.Engine, yaml string) {
	r.t.Helper()
	cfg, err := config.Parse([]byte(yaml))
	if err != nil {
		r.t.Fatal(err)
	}
	r.reg.SetAlerts(eng)
	if err := r.reg.SetRules(cfg.Alerts.Rules); err != nil {
		r.t.Fatal(err)
	}
}

// A restart does not end the alerts of the rules: the tracker starts again with no object, and
// an object that is not known is not one that went down. The end waits for the descent, observed
// for the duration of the rule.
func TestARestartDoesNotEndTheAlertOfARuleStillCrossed(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	eng, hook := r.alerting()
	cycle := func() {
		r.runAgents(1)
		r.observe(eng)
	}
	for i := 0; i < 6; i++ {
		cycle()
	}
	if got := hook.phases(); got != "rule_crossed:cpu-hot:start" {
		t.Fatalf("the webhook: %s", got)
	}

	r.restart(eng, ruleAgentsYAML)
	// The value is still over the threshold: the problem is there for the duration, and it is not
	// told over, nor told again.
	for i := 0; i < 8; i++ {
		cycle()
		if _, ok := r.ruleIssueOf("cpu-hot"); !ok {
			t.Fatalf("the problem is gone %d minutes after the restart, the value being still over", i)
		}
	}
	if got := hook.phases(); got != "rule_crossed:cpu-hot:start" {
		t.Fatalf("after the restart: %s", got)
	}

	// It goes down: the end comes after the duration under the threshold, as without a restart.
	r.sim.SetSaturated(4, false)
	for i := 0; i < 5; i++ {
		cycle()
	}
	if got := hook.phases(); got != "rule_crossed:cpu-hot:start" {
		t.Fatalf("over before the duration under the threshold: %s", got)
	}
	cycle()
	if got := hook.phases(); got != "rule_crossed:cpu-hot:start rule_crossed:cpu-hot:end" {
		t.Fatalf("the end: %s", got)
	}
}

// After a restart whose first readings lack a value (agents not fresh yet), the alert is not told
// over either, before the duration without it.
func TestARestartWithoutFreshAgentsDoesNotEndTheAlert(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	eng, hook := r.alerting()
	for i := 0; i < 6; i++ {
		r.runAgents(1)
		r.observe(eng)
	}
	r.restart(eng, ruleAgentsYAML)
	// Nothing is read from the agents for the next six minutes: after two, their last values are not of now.
	for i := 0; i < 6; i++ {
		r.clk.Advance(time.Minute)
		r.observe(eng)
	}
	if got := hook.phases(); got != "rule_crossed:cpu-hot:start" {
		t.Fatalf("told over with no reading: %s", got)
	}
}

// A rule says which clusters it is limited to, those that the reader sees: none for the rules of all the clusters,
// the cluster alone, or the others it also covers (this one first, whatever the order of the file).
func TestARuleSaysTheClustersItIsLimitedTo(t *testing.T) {
	r := rigRules(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n  - id: other\n    name: Other\n    sim: small\nalerts:\n  rules:\n"+
		"    - {name: everywhere, metric: topic.bytes, op: \">\", value: 1000}\n"+
		"    - {name: alone, metric: topic.bytes, op: \">\", value: 1000, clusters: [demo]}\n"+
		"    - {name: pair, metric: topic.bytes, op: \">\", value: 1000, clusters: [other, demo]}\n")
	var demo struct {
		Items []ruleOut `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/rules", &demo); status != 200 {
		t.Fatalf("status %d", status)
	}
	want := map[string][]string{"everywhere": nil, "alone": {"demo"}, "pair": {"demo", "other"}}
	if len(demo.Items) != len(want) {
		t.Fatalf("%+v", demo.Items)
	}
	for _, it := range demo.Items {
		if !slices.Equal(it.Clusters, want[it.Name]) {
			t.Errorf("%s: clusters %v, want %v", it.Name, it.Clusters, want[it.Name])
		}
	}
}

// A rule that names clusters is told to a reader by those that they see: whoever sees only a rule's first cluster is
// not told the others (not even that they exist).
func TestARuleTellsOnlyTheClustersTheReaderSees(t *testing.T) {
	yaml := `
auth:
  mode: local
clusters:
  - {id: a, sim: small}
  - {id: b, sim: small}
  - {id: c, sim: small}
alerts:
  rules:
    - {name: wide, metric: topic.bytes, op: ">", value: 1000, clusters: [a, c]}
`
	rr := serveRoles(t, yaml)
	cfg, err := config.Parse([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	if err := rr.reg.SetRules(cfg.Alerts.Rules); err != nil {
		t.Fatal(err)
	}
	rr.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleReader})
	rr.addLocal("bob", auth.RoleNone, map[string]auth.Role{"a": auth.RoleReader, "c": auth.RoleReader})
	for who, want := range map[string][]string{"alice": {"a"}, "bob": {"a", "c"}} {
		status, body := rr.must(who, localPassword).do("GET", "/api/v1/clusters/a/rules", nil)
		if status != 200 {
			t.Fatalf("%s: %d %s", who, status, body)
		}
		var out struct {
			Items []ruleOut `json:"items"`
		}
		if err := json.Unmarshal([]byte(body), &out); err != nil || len(out.Items) != 1 {
			t.Fatalf("%s: %v %s", who, err, body)
		}
		if got := out.Items[0].Clusters; !slices.Equal(got, want) {
			t.Errorf("%s sees %v, want %v", who, got, want)
		}
	}
}
