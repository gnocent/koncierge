package clusters

import (
	"testing"
	"time"

	"koncierge/internal/rules"
)

func cpuHot(v float64, severity string) rules.Spec {
	return rules.Spec{Name: "cpu-hot", Metric: "broker.process_cpu", Op: ">", Value: &v, For: 5 * time.Minute, Severity: severity}
}

// Swapping the rules while the cluster runs keeps what the tracker knows of a rule that did not change
// (only its severity did), starts again for one whose threshold changed, and a rule that is new is followed
// from the next cycle.
func TestHotRulesKeepTheStateOfARuleThatDidNotChange(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	eng, hook := r.alerting()
	cycle := func() {
		r.runAgents(1)
		r.observe(eng)
	}
	for i := 0; i < 6; i++ {
		cycle()
	}
	if _, ok := r.ruleIssueOf("cpu-hot"); !ok {
		t.Fatal("the rule does not hold")
	}
	// Same name, same key, other severity: still in, without a second beginning.
	swap, err := r.reg.PrepareRules([]rules.Spec{cpuHot(0.4, "warn")})
	if err != nil {
		t.Fatal(err)
	}
	swap()
	iss, ok := r.ruleIssueOf("cpu-hot")
	if !ok || iss.Severity != "warn" {
		t.Fatalf("after a change of severity: %+v %v", iss, ok)
	}
	cycle()
	if got := hook.phases(); got != "rule_crossed:cpu-hot:start" {
		t.Errorf("the webhook: %s", got)
	}
	// Another threshold: the rule starts again, the duration has to run once more.
	swap, err = r.reg.PrepareRules([]rules.Spec{cpuHot(0.45, "warn")})
	if err != nil {
		t.Fatal(err)
	}
	swap()
	if _, ok := r.ruleIssueOf("cpu-hot"); ok {
		t.Error("a rule with another threshold is still in")
	}
	// The rule is gone: its set is gone.
	swap, _ = r.reg.PrepareRules(nil)
	swap()
	if r.c.rules.Load() != nil {
		t.Error("a set of rules without rules")
	}
	// A rule that does not compile is refused before anything is replaced.
	if _, err := r.reg.PrepareRules([]rules.Spec{{Name: "Bad"}}); err == nil {
		t.Error("a bad rule is prepared")
	}
	// A new rule is followed from the next cycles.
	swap, _ = r.reg.PrepareRules([]rules.Spec{cpuHot(0.4, "severe")})
	swap()
	for i := 0; i < 6; i++ {
		cycle()
	}
	if _, ok := r.ruleIssueOf("cpu-hot"); !ok {
		t.Error("the rule that is new is not followed")
	}
}

// The replay of a rule is kept by what the rule does: a rule whose limit alone changes starts again
// ("pending", then another count), two rules that cross at the same moments make one computation, and
// what a rule that was taken out had said is forgotten at the swap.
func TestReplayIsKeptByTheDefinitionOfTheRule(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	for range 130 {
		r.runAgents(1)
		if _, _, err := r.c.liveIssues(r.ctx); err != nil {
			t.Fatal(err)
		}
	}
	r.c.coll.Flush(r.ctx)
	if hot := r.replayed()["cpu-hot"].Replay; hot.State != replayOK || hot.Count != 1 {
		t.Fatalf("first replay: %+v", hot)
	}
	runs := r.c.replay.runs.Load()
	// A limit that the broker never reaches: another computation, and another count.
	swap, err := r.reg.PrepareRules([]rules.Spec{cpuHot(0.9, "severe")})
	if err != nil {
		t.Fatal(err)
	}
	swap()
	got := r.rulesNow()["cpu-hot"].Replay
	if got.State != replayPending {
		t.Errorf("a rule with another limit is served the old result: %+v", got)
	}
	if got := r.replayed()["cpu-hot"].Replay; got.State != replayOK || got.Count != 0 {
		t.Errorf("after the change of limit: %+v", got)
	}
	if n := r.c.replay.runs.Load(); n != runs+1 {
		t.Errorf("computations %d, want %d", n, runs+1)
	}
	// Two rules of the same definition: one computation.
	other := cpuHot(0.9, "info")
	other.Name = "cpu-hot-bis"
	swap, _ = r.reg.PrepareRules([]rules.Spec{cpuHot(0.9, "severe"), other})
	swap()
	runs = r.c.replay.runs.Load()
	both := r.replayed()
	if both["cpu-hot"].Replay.Count != 0 || both["cpu-hot-bis"].Replay.State != replayOK {
		t.Errorf("both: %+v", both)
	}
	if n := r.c.replay.runs.Load(); n != runs {
		t.Errorf("two rules of one definition made %d computations", n-runs)
	}
	// A rule taken out: its result is forgotten.
	swap, _ = r.reg.PrepareRules(nil)
	swap()
	r.c.replay.mu.Lock()
	n := len(r.c.replay.done)
	r.c.replay.mu.Unlock()
	if n != 0 {
		t.Errorf("%d results kept for rules that are gone", n)
	}
}

// A rule that is taken out while its alert sounds, or cut in the environment of the cluster: the alert is
// retired, its episode closes as cut and the webhook hears nothing more.
func TestARuleTakenOutOrCutWhileItSoundsSendsNoEnd(t *testing.T) {
	for name, next := range map[string][]rules.Spec{
		"taken out": nil,
		"cut here":  {func() rules.Spec { s := cpuHot(0.4, "severe"); s.OffIn = []string{"development"}; return s }()},
	} {
		t.Run(name, func(t *testing.T) {
			r := rigRules(t, ruleAgentsYAML)
			r.c.Cfg.Environment = "development"
			eng, hook := r.alerting()
			r.reg.SetAlerts(eng)
			cycle := func() {
				r.runAgents(1)
				r.observe(eng)
			}
			for i := 0; i < 6; i++ {
				cycle()
			}
			if got := hook.phases(); got != "rule_crossed:cpu-hot:start" {
				t.Fatalf("before: %s", got)
			}
			swap, err := r.reg.PrepareRules(next)
			if err != nil {
				t.Fatal(err)
			}
			swap()
			r.reg.RetireCutAlerts(r.ctx)
			for i := 0; i < 8; i++ {
				cycle()
			}
			if got := hook.phases(); got != "rule_crossed:cpu-hot:start" {
				t.Errorf("after: %s", got)
			}
			left, _ := r.server.Store().Alerts(r.ctx, "demo")
			for _, a := range left {
				if a.Kind == "rule_crossed" {
					t.Errorf("the alert of the rule is left: %s", a.ID)
				}
			}
			eps, err := r.server.Store().EpisodesBetween(r.ctx, []string{"demo"}, 0, r.clk.Now().UnixMilli()+1)
			found := false
			for _, e := range eps {
				if e.Kind == "rule_crossed" {
					found = true
					if e.ClosedBy != "rule_cut" || e.Closed == 0 {
						t.Errorf("episode: %+v", e)
					}
				}
			}
			if err != nil || !found {
				t.Errorf("no episode of the rule: %v", err)
			}
		})
	}
}
