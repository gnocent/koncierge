package assistant

import (
	"context"
	"testing"

	"koncierge/internal/diag"
)

// A rule with added conditions is worded with all of them, and the facts give what each measured on the object; a rule
// without any is worded as before.
func TestARuleWithAddedConditionsIsWordedWithAllOfThem(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: prod\n    sim: small\n")
	info := diag.RuleInfo{Metric: "broker.process_cpu", Op: ">", Value: 0.9, Unit: "ratio", For: 10 * 60_000,
		And: []diag.RuleAnd{{Metric: "broker.network_idle", Op: "<", Value: 0.2, Unit: "ratio"}}}
	iss := diag.RuleIssue("cpu-busy", "warn", info, []diag.Crossing{{Object: "7", Value: 0.95, Added: []float64{0.1}}})
	for lang, want := range map[string][2]string{
		"en": {"The rule cpu-busy is crossed: broker.process_cpu > 90% and broker.network_idle < 20% for 10 min (broker 7).", "95%; broker.network_idle 10%"},
		"fr": {"La règle cpu-busy est franchie : broker.process_cpu > 90 % et broker.network_idle < 20 % pendant 10 min (broker 7).", "95 %; broker.network_idle 10 %"},
	} {
		d, err := b.cat.AlertDiagnoser(b.clk.Now).In(lang).Diagnose(context.Background(), "prod", iss)
		if err != nil {
			t.Fatal(err)
		}
		if d.Summary != want[0] {
			t.Errorf("%s: summary %q, want %q", lang, d.Summary, want[0])
		}
		found := false
		for _, f := range d.Facts {
			found = found || f.Label == "Broker 7" && f.Value == want[1]
		}
		if !found {
			t.Errorf("%s: no fact %q: %+v", lang, want[1], d.Facts)
		}
	}
	r := &ruleOf{Metric: "broker.process_cpu", Op: ">", Value: 0.9, Unit: "ratio", For: 600_000, And: []ruleAnd{{Metric: "broker.network_idle", Op: "<", Value: 0.2, Unit: "ratio"}}}
	if got, want := r.condition(), "broker.process_cpu > 0.9 ratio and broker.network_idle < 20% for 10 min"; got != want {
		t.Errorf("condition %q, want %q", got, want)
	}
}
