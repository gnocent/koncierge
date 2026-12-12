package config

import (
	"strings"
	"testing"
)

// A cluster declares nothing or one of six environments; the rank follows the order of the list and an
// undeclared cluster comes last.
func TestTheEnvironmentOfAClusterIsCheckedAndRanked(t *testing.T) {
	const head = "clusters:\n  - id: a\n    sim: small\n"
	for i, env := range Environments {
		cfg, err := Parse([]byte(head + "    environment: " + env + "\n"))
		if err != nil {
			t.Fatalf("%s: %v", env, err)
		}
		if got := EnvironmentRank(cfg.Clusters[0].Environment); got != i+1 {
			t.Errorf("%s: rank %d", env, got)
		}
	}
	cfg, err := Parse([]byte(head))
	if err != nil || cfg.Clusters[0].Environment != "" || EnvironmentRank("") != UndeclaredRank || UndeclaredRank != len(Environments)+1 {
		t.Errorf("undeclared: %v %q", err, cfg.Clusters[0].Environment)
	}
	for _, bad := range []string{"prod", "Production", "staging"} {
		if _, err := Parse([]byte(head + "    environment: " + bad + "\n")); err == nil || !strings.Contains(err.Error(), "clusters[0].environment") || !strings.Contains(err.Error(), "production") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}
