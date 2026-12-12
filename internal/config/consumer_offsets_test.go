package config

import (
	"strings"
	"testing"
)

// The stream of __consumer_offsets is read by default on a real cluster and can be turned off;
// a simulated cluster has none unless it asks for one.
func TestTheStreamOfConsumerOffsetsIsReadByDefaultOnARealCluster(t *testing.T) {
	for _, c := range []struct {
		name, yaml string
		want       bool
	}{
		{"real, nothing said", "clusters:\n  - id: a\n    bootstrap: [a]\n", true},
		{"real, on", "clusters:\n  - id: a\n    bootstrap: [a]\n    collect: {consumer_offsets: true}\n", true},
		{"real, off", "clusters:\n  - id: a\n    bootstrap: [a]\n    collect: {consumer_offsets: false}\n", false},
		{"real, other settings of collect", "clusters:\n  - id: a\n    bootstrap: [a]\n    collect: {offsets_interval: 20s}\n", true},
		{"simulated, nothing said", "clusters:\n  - id: a\n    sim: small\n", false},
		{"simulated, on", "clusters:\n  - id: a\n    sim: small\n    collect: {consumer_offsets: true}\n", true},
		{"simulated, off", "clusters:\n  - id: a\n    sim: small\n    collect: {consumer_offsets: false}\n", false},
	} {
		cfg, err := Parse([]byte(c.yaml))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := cfg.Clusters[0].ReadsConsumerOffsets(); got != c.want {
			t.Errorf("%s: ReadsConsumerOffsets = %v, want %v", c.name, got, c.want)
		}
	}
}

// A value that is not a boolean is refused, and so is a misspelt key: the file is read strictly.
func TestTheSettingOfConsumerOffsetsIsChecked(t *testing.T) {
	for _, bad := range []string{
		"    collect: {consumer_offsets: sometimes}\n",
		"    collect: {consumer_offset: false}\n",
	} {
		if _, err := Parse([]byte("clusters:\n  - id: a\n    bootstrap: [a]\n" + bad)); err == nil {
			t.Errorf("accepted %q", strings.TrimSpace(bad))
		}
	}
}
