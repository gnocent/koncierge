package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/rules"
)

func fp(v float64) *float64 { return &v }

// Added values are joined by object; an object that a condition has no value for gets nil, and a rule without added
// conditions gets its readings back as they were.
func TestAndJoinsTheValuesOfTheAddedConditionsByObject(t *testing.T) {
	main := []rules.Reading{{Object: "1", Value: 5}, {Object: "2", Value: 6}}
	plain := slices.Clone(main)
	if got := joinAdded(main, nil); !slices.EqualFunc(got, plain, func(a, b rules.Reading) bool { return a.Object == b.Object && a.Value == b.Value && a.Added == nil }) {
		t.Fatalf("a rule without and: %+v", got)
	}
	got := joinAdded(main, [][]rules.Reading{
		{{Object: "2", Value: 0.7}, {Object: "9", Value: 1}},
		{{Object: "1", Value: 3}, {Object: "2", Value: 4}},
	})
	if len(got) != 2 || got[0].Added[0] != nil || *got[0].Added[1] != 3 || *got[1].Added[0] != 0.7 || *got[1].Added[1] != 4 {
		t.Fatalf("%+v", got)
	}
}

const andYAML = agentsYAML + `alerts:
  rules:
    - {name: plain, metric: broker.process_cpu, op: ">", value: 0.4}
    - {name: same, metric: broker.process_cpu, op: ">", value: 0.4, and: [{metric: broker.process_cpu, op: "<", value: 99}]}
    - {name: both, metric: broker.process_cpu, op: ">", value: 0.4, and: [{metric: broker.network_idle, op: ">", value: -1}]}
    - {name: not-both, metric: broker.process_cpu, op: ">", value: 0.4, and: [{metric: broker.process_cpu, op: "<", value: 0.2}]}
    - {name: no-value, metric: broker.process_cpu, op: ">", value: 0.4, and: [{metric: broker.network_idle, op: ">", value: -1}], brokers: [3]}
`

// A rule holds for an object only if its added conditions hold too; one that adds a condition every object meets answers
// as the same rule without it, and a condition that an object has no value for keeps it out.
func TestAndAnswersLikeTheRuleWithoutItWhenItAddsNothing(t *testing.T) {
	r := rigRules(t, andYAML)
	r.runEvaluating(2)
	plain, ok := r.ruleIssueOf("plain")
	if !ok {
		t.Fatal("no problem for the plain rule")
	}
	same, ok := r.ruleIssueOf("same")
	if !ok || same.Total != plain.Total || len(same.Items) != len(plain.Items) || same.Items[0].Name != plain.Items[0].Name ||
		*same.Items[0].Reading != *plain.Items[0].Reading || !slices.Equal(same.Focus.Brokers, plain.Focus.Brokers) {
		t.Fatalf("plain %+v, same %+v", plain, same)
	}
	if _, ok := r.ruleIssueOf("not-both"); ok {
		t.Error("a condition that no object meets")
	}
	if _, ok := r.ruleIssueOf("no-value"); ok {
		t.Error("broker 3 has no value")
	}
}
