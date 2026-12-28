package source

import "testing"

func TestConfigKind(t *testing.T) {
	for _, c := range []struct {
		key       string
		sensitive bool
		want      ConfigKind
	}{
		{"ssl.keystore.password", true, KindSecret},
		{"super.users", true, KindSecret},
		{"ssl.keystore.location", false, KindPath},
		{"ssl.truststore.location", false, KindPath},
		{"listener.name.ext.ssl.keystore.location", false, KindPath},
		{"zookeeper.ssl.truststore.location", false, KindPath},
		{"ssl.keystore.location", true, KindSecret},
		{"listener.name.ext.ssl.client.auth", false, KindOrdinary},
		{"log.dirs", false, KindOrdinary},
	} {
		if got := Kind(c.key, c.sensitive); got != c.want {
			t.Errorf("%s (sensitive %v): %d, want %d", c.key, c.sensitive, got, c.want)
		}
	}
}

// What the cluster says read only applies at a restart, unless it holds a value set on the fly (franz-go#91).
func TestConfigValueHot(t *testing.T) {
	for _, c := range []struct {
		e    ConfigEntry
		want bool
	}{
		{ConfigEntry{Source: "STATIC_BROKER_CONFIG"}, true},
		{ConfigEntry{Source: "STATIC_BROKER_CONFIG", ReadOnly: true}, false},
		{ConfigEntry{Source: "DYNAMIC_BROKER_CONFIG", ReadOnly: true}, true},
		{ConfigEntry{Source: "DYNAMIC_DEFAULT_BROKER_CONFIG", ReadOnly: true}, true},
		{ConfigEntry{Source: "DEFAULT_CONFIG", ReadOnly: true}, false},
	} {
		if got := c.e.Hot(); got != c.want {
			t.Errorf("%+v: %v", c.e, got)
		}
	}
}
