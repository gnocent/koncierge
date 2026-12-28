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
// periodic reading asks for them for the brokers, never for the topics (it is the one that reads thousands of them), and
// keeps of a broker only the chains of two origins or more, without any value of a secret.
func TestOneConfigAsksForTheSynonymsAndThePeriodicReadingOnlyForTheBrokers(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC))
	fc, k := onFake(t, KafkaOptions{Clock: clk, ConfigInterval: time.Minute}, kfake.NumBrokers(1), kfake.SeedTopics(1, "t"))
	var withSynonyms, without, topicsWith, brokersWithout atomic.Int64
	var asked atomic.Bool // the readings of one object, after the periodic one
	str := func(s string) *string { return &s }
	fc.ControlKey(int16(kmsg.DescribeConfigs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.DescribeConfigsRequest)
		if r.IncludeSynonyms {
			withSynonyms.Add(1)
		} else {
			without.Add(1)
		}
		for _, res := range r.Resources {
			if res.ResourceType == kmsg.ConfigResourceTypeTopic && r.IncludeSynonyms {
				topicsWith.Add(1)
			}
			if res.ResourceType == kmsg.ConfigResourceTypeBroker && !r.IncludeSynonyms {
				brokersWithout.Add(1)
			}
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
			// a secret with a chain of two, and a key with a single origin
			if r.IncludeSynonyms && !asked.Load() {
				p.ConfigSynonyms = append(p.ConfigSynonyms, p.ConfigSynonyms[0])
			}
			one := kmsg.NewDescribeConfigsResponseResourceConfig()
			one.Name, one.Value, one.Source = "num.io.threads", str("8"), kmsg.ConfigSourceDefaultConfig
			if r.IncludeSynonyms {
				sy := kmsg.NewDescribeConfigsResponseResourceConfigConfigSynonym()
				sy.Name, sy.Value, sy.Source = "num.io.threads", str("8"), kmsg.ConfigSourceDefaultConfig
				one.ConfigSynonyms = append(one.ConfigSynonyms, sy)
			}
			out.Configs = append(out.Configs, c, p, one)
			resp.Resources = append(resp.Resources, out)
		}
		return resp, nil, true
	})
	ctx := context.Background()

	topo, err := k.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if topicsWith.Load() != 0 || brokersWithout.Load() != 0 || withSynonyms.Load() == 0 || without.Load() == 0 {
		t.Fatalf("periodic reading: with %d (topics %d), without %d (brokers %d)", withSynonyms.Load(), topicsWith.Load(), without.Load(), brokersWithout.Load())
	}
	asked.Store(true)
	chains := map[string][]ConfigSynonym{}
	for _, e := range topo.Brokers[0].Settings {
		chains[e.Key] = e.Synonyms
	}
	if len(chains["retention.ms"]) != 3 || chains["num.io.threads"] != nil || len(chains["ssl.key.password"]) != 2 {
		t.Fatalf("kept chains: %+v", chains)
	}
	for _, sy := range chains["ssl.key.password"] {
		if sy.Value != "" {
			t.Fatalf("a secret in the kept chain: %+v", sy)
		}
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
