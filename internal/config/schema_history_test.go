package config

import (
	"strings"
	"testing"
)

// The topic and the cluster that hold the history of a registry are checked: a name Kafka accepts, a cluster of the file,
// a simulated cluster with a simulated one.
func TestSchemaRegistryHistorySettings(t *testing.T) {
	base := "clusters:\n  - id: a\n    sim: small\n    schema_registry: {sim: true, %s}\n  - id: b\n    sim: small\n  - id: c\n    bootstrap: [k:9092]\n"
	cases := []struct{ set, fail string }{
		{`history_topic: _schemas`, ""},
		{`history_topic: ""`, ""},
		{`history_topic: "bad name"`, "history_topic"},
		{`history_cluster: b`, ""},
		{`history_cluster: nope`, "not a cluster of the file"},
		{`history_cluster: c`, "simulated"},
	}
	for _, c := range cases {
		_, err := Parse([]byte(strings.Replace(base, "%s", c.set, 1)))
		switch {
		case c.fail == "" && err != nil:
			t.Errorf("%s: %v", c.set, err)
		case c.fail != "" && (err == nil || !strings.Contains(err.Error(), c.fail)):
			t.Errorf("%s: %v", c.set, err)
		}
	}
}

// sim_subjects asks the simulated registry for more subjects; it wants the history that dates them.
func TestSchemaRegistrySimSubjects(t *testing.T) {
	parse := func(settings string) (*Config, error) {
		return Parse([]byte("clusters:\n  - id: a\n    sim: small\n    schema_registry: {" + settings + "}\n"))
	}
	cfg, err := parse("sim: true, sim_history: true, sim_subjects: 20")
	if err != nil || cfg.Clusters[0].SchemaRegistry.SimSubjects != 20 {
		t.Fatalf("%v", err)
	}
	for settings, want := range map[string]string{
		"sim: true, sim_subjects: 20":                    "sim_history",
		"sim: true, sim_history: true, sim_subjects: -1": "negative",
	} {
		if _, err := parse(settings); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", settings, err, want)
		}
	}
}
