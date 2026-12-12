package config

import (
	"errors"
	"strings"
	"testing"

	"koncierge/internal/rules"
)

const eventsHead = "clusters:\n  - id: prod\n    sim: small\nalerts:\n"

func TestTheEventRulesAreRead(t *testing.T) {
	cfg, err := Parse([]byte(eventsHead + `  rules:
    - {name: cpu-high, metric: broker.process_cpu, op: ">", value: 0.9}
  events:
    - name: topics-prod-supprimes
      types: [topic_deleted]
      match: "^prod\\."
      severity: severe
    - name: changements-de-droits
      types: [acl_added, acl_removed, topic_config_changed, broker_config_changed]
      clusters: [prod]
`))
	if err != nil {
		t.Fatal(err)
	}
	ev := cfg.Alerts.Events
	if len(ev) != 2 || ev[0].Name != "topics-prod-supprimes" || ev[0].Level() != "severe" || ev[1].Level() != "warn" {
		t.Fatalf("events: %+v", ev)
	}
	// The match is found in the subject, the types and the clusters are the rule's.
	for _, c := range []struct {
		rule         int
		cluster, typ string
		subject      string
		want         bool
	}{
		{0, "prod", "topic_deleted", "prod.paiements", true},
		{0, "other", "topic_deleted", "prod.paiements", true}, // no clusters: all of them
		{0, "prod", "topic_deleted", "dev.paiements", false},
		{0, "prod", "topic_created", "prod.paiements", false},
		{1, "prod", "acl_added", "User:alice", true},
		{1, "other", "acl_added", "User:alice", false},
	} {
		if got := ev[c.rule].Matches(c.cluster, c.typ, c.subject); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
	// Without a section there is none.
	if cfg, err = Parse(nil); err != nil || len(cfg.Alerts.Events) != 0 {
		t.Errorf("default: %v %v", cfg, err)
	}
}

func TestAWrongEventRuleIsRefusedWithItsName(t *testing.T) {
	for _, c := range []struct{ name, body, want string }{
		{"unknown type", "{name: a, types: [topic_vanished]}", `alerts.events "a": types: "topic_vanished" is not a type of event`},
		{"no type", "{name: a}", `alerts.events "a": types is required`},
		{"no name", "{types: [topic_created]}", `alerts.events[0]: name "": expected lowercase letters, digits and dashes`},
		{"bad name", "{name: Topics, types: [topic_created]}", `name "Topics": expected lowercase letters`},
		{"bad expression", `{name: a, types: [topic_created], match: "(prod"}`, `alerts.events "a": match "(prod"`},
		{"unknown cluster", "{name: a, types: [topic_created], clusters: [dev]}", `alerts.events "a": clusters: "dev" is not a cluster of the file`},
		{"bad severity", "{name: a, types: [topic_created], severity: critical}", `alerts.events "a": severity "critical": expected info, warn, severe`},
	} {
		_, err := Parse([]byte(eventsHead + "  events:\n    - " + c.body + "\n"))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
	// A name is one list with the thresholds, and with the other rules of events.
	_, err := Parse([]byte(eventsHead + `  rules:
    - {name: same, metric: broker.process_cpu, op: ">", value: 0.9}
  events:
    - {name: same, types: [topic_created]}
`))
	if err == nil || !strings.Contains(err.Error(), `alerts.events "same": name used twice`) {
		t.Errorf("a threshold's name: %v", err)
	}
	_, err = Parse([]byte(eventsHead + "  events:\n    - {name: a, types: [topic_created]}\n    - {name: a, types: [topic_deleted]}\n"))
	if err == nil || !strings.Contains(err.Error(), `alerts.events "a": name used twice`) {
		t.Errorf("an event rule's name: %v", err)
	}
}

func TestAnEventRuleExceptsObjectsAndIsCutByEnvironment(t *testing.T) {
	cfg, err := Parse([]byte(eventsHead + `  events:
    - name: topics-prod-recrees
      types: [topic_deleted, topic_created]
      match: "^prod\\."
      except: "^prod\\.tmp-"
      off_in: [integration, development]
      severity: severe
    - name: avant
      types: [broker_left]
`))
	if err != nil {
		t.Fatal(err)
	}
	r := cfg.Alerts.Events[0]
	for subject, want := range map[string]bool{"prod.paiements": true, "prod.tmp-x": false, "dev.paiements": false} {
		if got := r.Matches("prod", "topic_created", subject); got != want {
			t.Errorf("%s: %v", subject, got)
		}
	}
	if r.AppliesEnv("development") || !r.AppliesEnv("production") || !r.AppliesEnv("") {
		t.Error("the environments")
	}
	// A rule of before has neither: it matches and applies everywhere, as it did.
	if old := cfg.Alerts.Events[1]; !old.Matches("prod", "broker_left", "3") || !old.AppliesEnv("development") || !old.AppliesEnv("") {
		t.Error("a rule of before")
	}
}

func TestAWrongEventRuleSaysItsFieldAndItsCode(t *testing.T) {
	for name, tc := range map[string]struct{ rule, field, code string }{
		"name":         {`{name: Bad, types: [topic_created]}`, "name", "bad_name"},
		"twice":        {"{name: a, types: [topic_created]}\n    - {name: a, types: [topic_created]}", "name", "duplicate_name"},
		"no types":     {`{name: a}`, "types", "types_required"},
		"unknown type": {`{name: a, types: [nope]}`, "types", "unknown_type"},
		"severity":     {`{name: a, types: [topic_created], severity: loud}`, "severity", "bad_severity"},
		"match":        {`{name: a, types: [topic_created], match: "("}`, "match", "bad_pattern"},
		"except":       {`{name: a, types: [topic_created], except: "("}`, "except", "bad_pattern"},
		"environment":  {`{name: a, types: [topic_created], off_in: [mars]}`, "off_in", "unknown_environment"},
		"env twice":    {`{name: a, types: [topic_created], off_in: [development, development]}`, "off_in", "duplicate_environment"},
		"cluster":      {`{name: a, types: [topic_created], clusters: [nope]}`, "clusters", "unknown_cluster"},
	} {
		_, err := Parse([]byte(eventsHead + "  events:\n    - " + tc.rule + "\n"))
		var fe *rules.FieldError
		if !errors.As(err, &fe) || fe.Field != tc.field || fe.Code != tc.code {
			t.Errorf("%s: %v", name, err)
		}
	}
}
