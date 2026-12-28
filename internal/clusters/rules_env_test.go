package clusters

import (
	"testing"

	"koncierge/internal/rules"
)

func ruleOf(t *testing.T, name string, offIn ...string) rules.Spec {
	t.Helper()
	v := 0.4
	return rules.Spec{Name: name, Metric: "broker.process_cpu", Op: ">", Value: &v, OffIn: offIn}
}

// A rule that is off in the environment of a cluster is not followed there; the same rule is on the
// clusters of the other environments, and on one that declares none unless it names "undeclared".
func TestRulesEnvDropsTheRulesThatAreOffInTheEnvironmentOfTheCluster(t *testing.T) {
	r := rigWith(t, agentsYAML)
	specs := []rules.Spec{ruleOf(t, "always"), ruleOf(t, "not-in-dev", "development"), ruleOf(t, "not-undeclared", "undeclared")}
	names := func() []string {
		set := r.c.rules.Load()
		if set == nil {
			return nil
		}
		var out []string
		for _, rule := range set.rules {
			out = append(out, rule.Name)
		}
		return out
	}
	for env, want := range map[string]string{
		"":            "always not-in-dev",
		"development": "always not-undeclared",
		"production":  "always not-in-dev not-undeclared",
	} {
		r.c.Cfg.Environment = env
		if err := r.reg.SetRules(specs); err != nil {
			t.Fatal(err)
		}
		got := ""
		for i, n := range names() {
			if i > 0 {
				got += " "
			}
			got += n
		}
		if got != want {
			t.Errorf("environment %q: %q, want %q", env, got, want)
		}
	}
	// Every rule off: the cluster follows none.
	r.c.Cfg.Environment = "development"
	if err := r.reg.SetRules([]rules.Spec{ruleOf(t, "x", "development")}); err != nil {
		t.Fatal(err)
	}
	if set := r.c.rules.Load(); set != nil && len(set.rules) > 0 {
		t.Error("rules followed on a cluster where all are off")
	}
}

func TestARuleCutHereIsListedAndNeverStepped(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	r.c.Cfg.Environment = "development"
	if err := r.reg.SetRules([]rules.Spec{ruleOf(t, "off-here", "development")}); err != nil {
		t.Fatal(err)
	}
	r.runAgents(1)
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	got, ok := r.rulesNow()["off-here"]
	if !ok || got.Active || got.StateNow != nil || got.Replay != nil {
		t.Fatalf("listed %v: %+v", ok, got)
	}
	set := r.c.rules.Load()
	if _, at, _ := set.track.Last(set.cut[0]); at != 0 {
		t.Error("a cut rule was stepped")
	}
}
