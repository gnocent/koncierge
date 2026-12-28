package sim

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/clock"
	"koncierge/internal/source"
)

func TestSimBrokerConfigIsWhole(t *testing.T) {
	ctx := context.Background()
	c := NewSpec(Spec{Racks: []string{"a"}, BrokerOverrides: map[int32]map[string]string{1: {"num.io.threads": "16"}}}, clock.NewManual(t0))
	read := func() map[string]source.ConfigEntry {
		entries, err := c.BrokerConfig(ctx, 1)
		if err != nil {
			t.Fatal(err)
		}
		topo, err := c.Topology(ctx)
		if err != nil {
			t.Fatal(err)
		}
		byKey := map[string]source.ConfigEntry{}
		for _, e := range entries {
			if _, twice := byKey[e.Key]; twice {
				t.Errorf("%s twice", e.Key)
			}
			byKey[e.Key] = e
		}
		all, err := json.Marshal([]any{entries, topo.Brokers})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(all), "witness-secret") {
			t.Error("a secret is given")
		}
		collected, err := json.Marshal(topo.Brokers)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(collected), "witness-path") {
			t.Error("a path is in the reading of the topology")
		}
		return byKey
	}

	got := read()
	if len(brokerDoc) != 315 {
		t.Errorf("%d settings in the documentation of 3.9", len(brokerDoc))
	}
	for _, s := range brokerDoc {
		if e, ok := got[s.key]; !ok || e.Type != s.typ || e.ReadOnly != s.readOnly {
			t.Errorf("%s: %+v", s.key, e)
		}
	}
	for key, want := range map[string]source.ConfigEntry{
		"background.threads":                                {Value: "10", Source: source.ConfigDefault},
		"log.retention.hours":                               {Value: "168", Source: source.ConfigStaticBroker, ReadOnly: true},
		"num.io.threads":                                    {Value: "16", Source: source.ConfigStaticBroker},
		"ssl.keystore.password":                             {Source: source.ConfigStaticBroker, Sensitive: true},
		"ssl.keystore.location":                             {Value: SimKeystore, Source: source.ConfigStaticBroker},
		"ssl.truststore.location":                           {Value: SimTruststore, Source: source.ConfigStaticBroker},
		"listener.name.replication.ssl.truststore.location": {Value: SimListenerTruststore, Source: source.ConfigStaticBroker},
	} {
		e := got[key]
		if e.Value != want.Value || e.Source != want.Source || e.Sensitive != want.Sensitive || (want.ReadOnly && !e.ReadOnly) {
			t.Errorf("%s: %+v, want %+v", key, e, want)
		}
	}

	for key, v := range map[string]string{
		"ssl.keystore.password":                             SimSecret + "-changed",
		"ssl.keystore.location":                             "/witness-path/changed.jks",
		"listener.name.replication.ssl.truststore.location": "/witness-path/changed-too.jks",
	} {
		if err := c.SetBrokerConfig(1, key, v); err != nil {
			t.Fatal(err)
		}
	}
	got = read()
	if v := got["ssl.keystore.location"].Value; v != "/witness-path/changed.jks" {
		t.Errorf("changed path: %q", v)
	}
}
