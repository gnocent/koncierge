package source

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/clock"
)

// The reading of one topic or one broker asks for the synonyms and brings back the type and the chain; the
// periodic reading of the topology does not ask for them (it is the one that reads thousands of topics).
func TestOneConfigAsksForTheSynonymsAndThePeriodicReadingDoesNot(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC))
	fc, k := onFake(t, KafkaOptions{Clock: clk, ConfigInterval: time.Minute}, kfake.NumBrokers(1), kfake.SeedTopics(1, "t"))
	var withSynonyms, without atomic.Int64
	str := func(s string) *string { return &s }
	fc.ControlKey(int16(kmsg.DescribeConfigs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.DescribeConfigsRequest)
		if r.IncludeSynonyms {
			withSynonyms.Add(1)
		} else {
			without.Add(1)
		}
		resp := r.ResponseKind().(*kmsg.DescribeConfigsResponse)
		for _, res := range r.Resources {
			out := kmsg.NewDescribeConfigsResponseResource()
			out.ResourceType, out.ResourceName = res.ResourceType, res.ResourceName
			c := kmsg.NewDescribeConfigsResponseResourceConfig()
			c.Name, c.Value, c.Source, c.ConfigType = "retention.ms", str("86400000"), kmsg.ConfigSourceDynamicTopicConfig, kmsg.ConfigTypeLong
			if r.IncludeSynonyms {
				for _, s := range []struct {
					name, value string
					src         kmsg.ConfigSource
				}{
					{"retention.ms", "86400000", kmsg.ConfigSourceDynamicTopicConfig},
					{"log.retention.hours", "168", kmsg.ConfigSourceStaticBrokerConfig},
					{"log.retention.ms", "604800000", kmsg.ConfigSourceDefaultConfig},
				} {
					sy := kmsg.NewDescribeConfigsResponseResourceConfigConfigSynonym()
					sy.Name, sy.Value, sy.Source = s.name, str(s.value), s.src
					c.ConfigSynonyms = append(c.ConfigSynonyms, sy)
				}
			}
			p := kmsg.NewDescribeConfigsResponseResourceConfig()
			p.Name, p.Value, p.IsSensitive, p.Source = "ssl.key.password", str("secret"), true, kmsg.ConfigSourceStaticBrokerConfig
			if r.IncludeSynonyms {
				sy := kmsg.NewDescribeConfigsResponseResourceConfigConfigSynonym()
				sy.Name, sy.Value, sy.Source = "ssl.key.password", str("secret"), kmsg.ConfigSourceStaticBrokerConfig
				p.ConfigSynonyms = append(p.ConfigSynonyms, sy)
			}
			out.Configs = append(out.Configs, c, p)
			resp.Resources = append(resp.Resources, out)
		}
		return resp, nil, true
	})
	ctx := context.Background()

	if _, err := k.Topology(ctx); err != nil {
		t.Fatal(err)
	}
	if withSynonyms.Load() != 0 || without.Load() == 0 {
		t.Fatalf("the periodic reading asked for the synonyms: with %d, without %d", withSynonyms.Load(), without.Load())
	}

	for name, read := range map[string]func() ([]ConfigEntry, error){
		"topic":  func() ([]ConfigEntry, error) { return k.TopicConfig(ctx, "t") },
		"broker": func() ([]ConfigEntry, error) { return k.BrokerConfig(ctx, 0) },
	} {
		entries, err := read()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var ret, pw *ConfigEntry
		for i := range entries {
			switch entries[i].Key {
			case "retention.ms":
				ret = &entries[i]
			case "ssl.key.password":
				pw = &entries[i]
			}
		}
		if ret == nil || ret.Type != "LONG" || len(ret.Synonyms) != 3 {
			t.Fatalf("%s: retention.ms = %+v", name, ret)
		}
		if got := ret.Synonyms[1]; got.Name != "log.retention.hours" || got.Value != "168" || got.Source != "STATIC_BROKER_CONFIG" {
			t.Errorf("%s: second synonym %+v", name, got)
		}
		if pw == nil || pw.Value != "" || len(pw.Synonyms) != 1 || pw.Synonyms[0].Value != "" {
			t.Errorf("%s: a sensitive entry shows its value: %+v", name, pw)
		}
	}
}

// The effective retention.bytes, segment.bytes, max.message.bytes and remote.storage.enable reach the topology,
// whatever source sets them (here the default of the broker), and stay 0 when the configuration is not read.
func TestTheTopologyCarriesTheEffectiveSizesOfATopic(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC))
	fc, k := onFake(t, KafkaOptions{Clock: clk, ConfigInterval: time.Minute}, kfake.NumBrokers(1), kfake.SeedTopics(1, "t"))
	str := func(s string) *string { return &s }
	fc.ControlKey(int16(kmsg.DescribeConfigs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.DescribeConfigsRequest)
		resp := r.ResponseKind().(*kmsg.DescribeConfigsResponse)
		for _, res := range r.Resources {
			out := kmsg.NewDescribeConfigsResponseResource()
			out.ResourceType, out.ResourceName = res.ResourceType, res.ResourceName
			for _, kv := range [][2]string{{"retention.bytes", "53687091200"}, {"segment.bytes", "1073741824"}, {"max.message.bytes", "1048588"}, {"remote.storage.enable", "true"}} {
				c := kmsg.NewDescribeConfigsResponseResourceConfig()
				c.Name, c.Value, c.Source = kv[0], str(kv[1]), kmsg.ConfigSourceDefaultConfig
				out.Configs = append(out.Configs, c)
			}
			resp.Resources = append(resp.Resources, out)
		}
		return resp, nil, true
	})
	topo, err := k.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	tp := topo.Topic("t")
	if tp.RetentionBytes != 53687091200 || tp.SegmentBytes != 1073741824 || tp.MaxMessageBytes != 1048588 || !tp.RemoteStorage {
		t.Errorf("topic: %+v", tp)
	}
}
