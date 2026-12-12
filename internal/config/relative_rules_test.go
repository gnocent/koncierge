package config

import (
	"strings"
	"testing"
	"time"
)

func TestARelativeRuleIsReadAndItsMistakesRefused(t *testing.T) {
	const head = "clusters:\n  - id: prod\n    sim: small\nalerts:\n  rules:\n"
	cfg, err := Parse([]byte(head + `    - name: chute-production
      metric: topic.produced
      vs: 1d
      op: "<"
      value: -50
      floor: 10
      for: 10m
      match: "^prod\\."
`))
	if err != nil {
		t.Fatal(err)
	}
	r := cfg.Alerts.Rules[0]
	if r.Vs != "1d" || *r.Floor != 10 || *r.Value != -50 || r.For != 10*time.Minute {
		t.Errorf("%+v", r)
	}
	for name, tc := range map[string]struct{ rule, want string }{
		"vs 2h":            {"vs: 2h", "vs"},
		"floor without vs": {"floor: 10", "floor"},
		"no series":        {"vs: 1h\n      metric: host.net_receive_bytes", "no series"},
	} {
		body := "name: r1\n      metric: topic.produced\n      op: \"<\"\n      value: -50\n      " + tc.rule
		if name == "no series" {
			body = "name: r1\n      op: \"<\"\n      value: -50\n      " + tc.rule
		}
		_, err := Parse([]byte(head + "    - " + body + "\n"))
		if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), `"r1"`) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
