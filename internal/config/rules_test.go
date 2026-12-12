package config

import (
	"strings"
	"testing"
	"time"
)

const rulesHead = "alerts:\n  rules:\n"

func TestTheRulesOfTheAlertsAreRead(t *testing.T) {
	cfg, err := Parse([]byte(`clusters:
  - id: prod
    sim: small
alerts:
  rules:
    - name: network-threads-busy
      metric: broker.network_idle
      op: "<"
      value: 0.3
      for: 5m
      severity: severe
      clusters: [prod]
      brokers: [1, 2]
    - name: payments-late
      metric: group.lag_seconds
      op: ">"
      value: 120
      match: "^payments-"
`))
	if err != nil {
		t.Fatal(err)
	}
	r := cfg.Alerts.Rules
	if len(r) != 2 || r[0].Name != "network-threads-busy" || r[0].For != 5*time.Minute || r[0].Severity != "severe" || *r[0].Value != 0.3 || r[1].Match != "^payments-" {
		t.Errorf("%+v", r)
	}
	if none, err := Parse(nil); err != nil || len(none.Alerts.Rules) != 0 {
		t.Errorf("no rules: %v %+v", err, none.Alerts.Rules)
	}
}

// A rule that is wrong stops the start, and the message names it.
func TestARuleThatIsWrongIsRefusedWithItsName(t *testing.T) {
	const clusters = "clusters:\n  - id: prod\n    sim: small\n"
	for name, tc := range map[string]struct{ rule, want string }{
		"metric":      {"name: r1\n      metric: broker.nope\n      op: \"<\"\n      value: 1", `"r1"`},
		"operator":    {"name: r2\n      metric: broker.network_idle\n      op: \"=\"\n      value: 1", `"r2"`},
		"bare >":      {"name: r3\n      metric: broker.network_idle\n      op: >\n      value: 1", `"r3"`},
		"regex":       {"name: r4\n      metric: topic.bytes\n      op: \">\"\n      value: 1\n      match: \"(\"", `"r4"`},
		"duration":    {"name: r5\n      metric: topic.bytes\n      op: \">\"\n      value: 1\n      for: -1m", `"r5"`},
		"severity":    {"name: r6\n      metric: topic.bytes\n      op: \">\"\n      value: 1\n      severity: panic", `"r6"`},
		"no value":    {"name: r7\n      metric: topic.bytes\n      op: \">\"", `"r7"`},
		"cluster":     {"name: r8\n      metric: topic.bytes\n      op: \">\"\n      value: 1\n      clusters: [staging]", `"r8"`},
		"cluster id":  {"name: r9\n      metric: topic.bytes\n      op: \">\"\n      value: 1\n      clusters: [staging]", "staging"},
		"brokers":     {"name: r10\n      metric: topic.bytes\n      op: \">\"\n      value: 1\n      brokers: [1]", `"r10"`},
		"a bad name":  {"name: Not Good\n      metric: topic.bytes\n      op: \">\"\n      value: 1", "Not Good"},
		"no name":     {"metric: topic.bytes\n      op: \">\"\n      value: 1", "name"},
		"a duplicate": {"name: dup\n      metric: topic.bytes\n      op: \">\"\n      value: 1\n    - name: dup\n      metric: topic.produced\n      op: \"<\"\n      value: 1", `"dup"`},
	} {
		_, err := Parse([]byte(clusters + rulesHead + "    - " + tc.rule + "\n"))
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "alerts.rules") {
			t.Errorf("%s: %q lacks %s", name, err, tc.want)
		}
	}
}

// A mistyped key of a rule is not ignored.
func TestARuleWithAKeyThatDoesNotExistIsRefused(t *testing.T) {
	_, err := Parse([]byte(rulesHead + "    - {name: r, metric: topic.bytes, op: \">\", value: 1, duration: 5m}\n"))
	if err == nil || !strings.Contains(err.Error(), "duration") {
		t.Errorf("%v", err)
	}
}
