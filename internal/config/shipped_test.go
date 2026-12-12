package config

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/rules"
)

const shippedBase = "clusters:\n  - id: a\n    sim: small\nalerts:\n  shipped:\n"

func TestTheShippedEntriesAreRead(t *testing.T) {
	cfg, err := Parse([]byte(shippedBase + "    - {name: retention_risk, off_in: [integration, development]}\n    - {name: group_emptied, off_in: []}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Alerts.Shipped) != 2 {
		t.Fatalf("%+v", cfg.Alerts.Shipped)
	}
	rr, _ := rules.LookupShipped("retention_risk")
	ge, _ := rules.LookupShipped("group_emptied")
	pf, _ := rules.LookupShipped("producer_silent")
	if got := cfg.Alerts.OffInOf(rr); !slices.Equal(got, []string{"integration", "development"}) {
		t.Errorf("retention_risk: %v", got)
	}
	if got := cfg.Alerts.OffInOf(ge); got == nil || len(got) != 0 { // an entry that cuts nowhere: activated everywhere
		t.Errorf("group_emptied: %#v", got)
	}
	if got := cfg.Alerts.OffInOf(pf); len(got) != 0 {
		t.Errorf("producer_silent: %v", got)
	}
	// Without an entry, the default.
	if got := (Alerts{}).OffInOf(ge); len(got) != 7 {
		t.Errorf("default of group_emptied: %v", got)
	}
}

func TestAWrongShippedEntryIsRefusedWithItsField(t *testing.T) {
	for name, tc := range map[string]struct{ entry, field, code string }{
		"unknown problem":     {"{name: nope}", "name", "unknown_problem"},
		"cannot be cut":       {"{name: storage_failed, off_in: [development]}", "name", "not_cuttable"},
		"unknown environment": {"{name: retention_risk, off_in: [staging]}", "off_in", "unknown_environment"},
		"environment twice":   {"{name: retention_risk, off_in: [development, development]}", "off_in", "duplicate_environment"},
		"twice":               {"{name: retention_risk}\n    - {name: retention_risk}", "name", "duplicate_name"},
	} {
		_, err := Parse([]byte(shippedBase + "    - " + tc.entry + "\n"))
		var fe *rules.FieldError
		if err == nil || !errors.As(err, &fe) || fe.Field != tc.field || fe.Code != tc.code || !strings.Contains(err.Error(), "alerts.shipped") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTheShippedAreHot(t *testing.T) {
	next := Alerts{Shipped: []ShippedSetting{{Name: "retention_risk", OffIn: []string{"development"}}}}
	if hot, cold := AlertsChange(Alerts{}, next); !slices.Equal(hot, []string{"shipped"}) || cold != nil {
		t.Errorf("hot %v cold %v", hot, cold)
	}
	if hot, _ := AlertsChange((Alerts{}).WithThresholds(next), next); hot != nil {
		t.Errorf("after the thresholds: %v", hot)
	}
}

func TestTheShippedThresholdsAreRulesWithTheirDefaultsAndSettings(t *testing.T) {
	// No configuration: the three thresholds, at their defaults, after the rules of the operators.
	cfg, err := Parse([]byte("clusters:\n  - id: a\n    sim: small\nalerts:\n  rules:\n    - {name: mine, metric: broker.process_cpu, op: \">\", value: 0.5}\n"))
	if err != nil {
		t.Fatal(err)
	}
	specs := cfg.Alerts.RuleSpecs()
	if len(specs) != 5 || specs[0].Name != "mine" || specs[1].Name != "produce_failures" || specs[3].Name != "file_descriptors" || specs[4].Name != "broker_restarts" {
		t.Fatalf("%+v", specs)
	}
	compiled, err := rules.CompileSet(specs)
	if err != nil || len(compiled) != 5 {
		t.Fatal(err)
	}
	if r := compiled[1]; r.Value != 0.1 || r.For.Minutes() != 5 || r.Severity != "warn" || r.Def.Name != "broker.produce_failed_ratio" || !r.IsShippedThreshold() {
		t.Errorf("%+v", r)
	}
	if r := compiled[3]; r.Value != 0.9 || r.Severity != "severe" {
		t.Errorf("%+v", r)
	}
	// A setting changes the value, the duration and the environments; the others stay.
	cfg, err = Parse([]byte(shippedBase + "    - {name: produce_failures, value: 0.2, for: 10m, off_in: [development]}\n"))
	if err != nil {
		t.Fatal(err)
	}
	compiled, err = rules.CompileSet(cfg.Alerts.RuleSpecs())
	if err != nil {
		t.Fatal(err)
	}
	if r := compiled[0]; r.Value != 0.2 || r.For.Minutes() != 10 || r.AppliesEnv("development") || !r.AppliesEnv("production") {
		t.Errorf("%+v", r)
	}
	if r := compiled[1]; r.Value != 0.1 {
		t.Errorf("fetch_failures: %+v", r)
	}
}

func TestAThresholdNameIsRefusedToARuleThatIsCreatedAndValueToAnotherProblem(t *testing.T) {
	for name, tc := range map[string]struct{ yaml, field, code string }{
		"created rule with a shipped name": {"clusters:\n  - id: a\n    sim: small\nalerts:\n  rules:\n    - {name: produce_failures, metric: broker.process_cpu, op: \">\", value: 0.5}\n", "name", "bad_name"},
		"value on another problem":         {shippedBase + "    - {name: broker_lost, value: 0.2}\n", "value", "not_a_threshold"},
		"for on another problem":           {shippedBase + "    - {name: broker_lost, for: 5m}\n", "value", "not_a_threshold"},
		"value over 100 %":                 {shippedBase + "    - {name: fetch_failures, value: 1.5}\n", "value", "value_out_of_range"},
		"value of 0":                       {shippedBase + "    - {name: fetch_failures, value: 0}\n", "value", "value_out_of_range"},
		"restarts, not a whole number":     {shippedBase + "    - {name: broker_restarts, value: 2.5}\n", "value", "value_not_a_count"},
		"restarts under 1":                 {shippedBase + "    - {name: broker_restarts, value: 0.5}\n", "value", "value_not_a_count"},
		"negative duration":                {shippedBase + "    - {name: fetch_failures, for: -1m}\n", "for", "negative_for"},
		"unknown environment":              {shippedBase + "    - {name: fetch_failures, off_in: [mars]}\n", "off_in", "unknown_environment"},
		"written twice":                    {shippedBase + "    - {name: fetch_failures}\n    - {name: fetch_failures}\n", "name", "duplicate_name"},
	} {
		_, err := Parse([]byte(tc.yaml))
		var fe *rules.FieldError
		if !errors.As(err, &fe) || fe.Field != tc.field || fe.Code != tc.code {
			t.Errorf("%s: %v", name, err)
		}
	}
}
