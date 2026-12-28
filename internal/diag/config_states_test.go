package diag

import (
	"slices"
	"testing"

	"koncierge/internal/source"
)

func settingsBroker(id int32, entries ...source.ConfigEntry) source.Broker {
	return source.Broker{ID: id, Settings: entries}
}

func set(key, value string) source.ConfigEntry {
	return source.ConfigEntry{Key: key, Value: value, Source: source.ConfigStaticBroker, ReadOnly: true}
}

func std(key, value string) source.ConfigEntry {
	return source.ConfigEntry{Key: key, Value: value, Source: source.ConfigDefault}
}

func TestConfigStates(t *testing.T) {
	brokers := []source.Broker{
		settingsBroker(1, set("num.io.threads", "16"), set("num.partitions", "3"), std("background.threads", "10"), set("broker.rack", "a"),
			set("ssl.keystore.location", "/k"), source.ConfigEntry{Key: "ssl.keystore.password", Sensitive: true}),
		settingsBroker(2, std("num.io.threads", "8"), set("num.partitions", "3"), std("background.threads", "10")),
		settingsBroker(3, std("num.io.threads", "8"), set("num.partitions", "3"), std("background.threads", "10")),
	}
	p := ComparePeers(brokers, 1)
	got := ConfigStates(p, brokers[0])
	for key, want := range map[string]string{"num.io.threads": ConfigApart, "num.partitions": ConfigSame, "background.threads": ConfigAtStd,
		"broker.rack": ConfigOwn, "ssl.keystore.location": ConfigOwn, "ssl.keystore.password": ConfigMasked} {
		if got[key] != want {
			t.Errorf("%s: %q, want %q", key, got[key], want)
		}
	}
	if len(p.Gaps) != 1 {
		t.Fatalf("gaps: %+v", p.Gaps)
	}
	if g := p.Gaps[0]; g.Domain != "network" || g.Hot == nil || !*g.Hot || g.Default != nil {
		t.Errorf("fields of the gap: %+v", g)
	}
	if st := ConfigStates(p, brokers[1])["num.io.threads"]; st != ConfigAtStd {
		t.Errorf("the majority at its default: %q", st)
	}
	// two releases at their own defaults, or a key that one of them does not have
	mixed := []source.Broker{settingsBroker(1, std("num.recovery.threads.per.data.dir", "1"), std("only.old", "x")),
		settingsBroker(2, std("num.recovery.threads.per.data.dir", "2"))}
	if p := ComparePeers(mixed, 1); len(p.Gaps) != 0 {
		t.Errorf("defaults that differ between releases: %+v", p.Gaps)
	}
}

func TestOwnKeysAreNeverAGap(t *testing.T) {
	own := []string{"broker.id", "node.id", "broker.rack", "process.roles", "listeners", "advertised.listeners", "log.dir", "log.dirs",
		"metadata.log.dir", "cordoned.log.dirs", "controller.quorum.voters", "controller.quorum.bootstrap.servers",
		"ssl.keystore.location", "ssl.truststore.location", "listener.name.x.ssl.keystore.location", "listener.name.x.ssl.truststore.location"}
	for _, key := range own {
		p := ComparePeers([]source.Broker{settingsBroker(1, set(key, "a")), settingsBroker(2, set(key, "b"))}, 1)
		if len(p.Gaps) != 0 || p.Tracked != 0 {
			t.Errorf("%s: %+v", key, p)
		}
	}
	const real = "listener.name.x.ssl.client.auth"
	p := ComparePeers([]source.Broker{settingsBroker(1, set(real, "required")), settingsBroker(2, set(real, "none"))}, 1)
	if len(p.Gaps) != 1 {
		t.Errorf("%s is a real gap: %+v", real, p.Gaps)
	}
}

// At a past date a key that is not kept is the default of the release: no gap with a broker that sets that value, and no
// conclusion when the default is not known.
func TestADefaultIsNoGapInThePast(t *testing.T) {
	eight, none := "8", source.BrokerDefault{}
	defs := map[string]source.BrokerDefault{"num.io.threads": {Value: &eight}, "compression.type": none}
	kept := func(id int32, defs map[string]source.BrokerDefault, kv ...string) source.Broker {
		c := map[string]string{"num.partitions": "3"}
		for i := 0; i < len(kv); i += 2 {
			c[kv[i]] = kv[i+1]
		}
		return source.Broker{ID: id, Config: c, Defaults: defs}
	}
	p := ComparePastPeers([]source.Broker{kept(1, defs, "num.io.threads", "8"), kept(2, defs)}, 1)
	if len(p.Gaps) != 0 || len(p.Unsure) != 0 {
		t.Errorf("set to the default: %+v", p)
	}
	p = ComparePastPeers([]source.Broker{kept(1, defs, "num.io.threads", "16", "compression.type", "lz4"), kept(2, defs)}, 1)
	if len(p.Gaps) != 2 || !p.Gaps[0].MajorityAbsent && !p.Gaps[0].Tie || p.Gaps[1].Default == nil || *p.Gaps[1].Default != "8" {
		t.Errorf("away from the default: %+v", p)
	}
	p = ComparePastPeers([]source.Broker{kept(1, defs, "num.io.threads", "16"), kept(2, nil)}, 1)
	if len(p.Gaps) != 0 || !slices.Equal(p.Unsure, []string{"num.io.threads"}) {
		t.Errorf("default not known: %+v", p)
	}
}
