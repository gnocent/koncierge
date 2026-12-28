package diag

import (
	"maps"
	"os"
	"strings"
	"testing"
)

// The keys of the documentation of the brokers (kafka.apache.org/{39,44}/configuration/broker-configs/).
func TestConfigDomain(t *testing.T) {
	for release, want := range map[string]map[string]int{
		"3.9": {"security": 87, "groups": 50, "replication": 29, "storage": 76, "network": 29, "topics": 9, "broker": 35},
		"4.4": nil,
	} {
		b, err := os.ReadFile("testdata/broker-config-keys-" + release + ".txt")
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]int{}
		for _, key := range strings.Fields(string(b)) {
			got[ConfigDomain(key)]++
		}
		if want != nil && !maps.Equal(got, want) {
			t.Errorf("%s: %v, want %v", release, got, want)
		}
		t.Log(release, got)
	}
	for key, want := range map[string]string{
		"listener.name.ext.ssl.client.auth":            "security",
		"early.start.listeners":                        "security",
		"group.coordinator.threads":                    "groups",
		"share.coordinator.state.topic.num.partitions": "groups",
		"num.replica.fetchers":                         "replication",
		"log.retention.hours":                          "storage",
		"advertised.listeners":                         "network",
		"num.partitions":                               "topics",
		"process.roles":                                "broker",
		"groupware.unknown":                            "broker",
	} {
		if got := ConfigDomain(key); got != want {
			t.Errorf("%s: %s, want %s", key, got, want)
		}
	}
}
