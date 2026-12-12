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
