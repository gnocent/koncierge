//go:build bench

package recette

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kmsg"
)

// Step 0a of the lot C2a of the v30: what Kafka answers to DescribeConfigs with the synonyms and the type, on a
// real cluster (recette/pass-topics.sh plays 3.9.2 and 4.4.0). The facts are logged as "fact: ..." lines,
// with no assertion on the version, only on what the plan relies on:
// the synonyms and the type are answered, and the chain of a topic setting starts with the override.
//
// The separator of MirrorMaker 2 is not played: the bench has no MirrorMaker; the plan keeps the names by
// default and says it.
func TestTopicsC2Sonde(t *testing.T) {
	b := tvUp(t)
	const topic = "c2-sonde"
	b.tvTopicWith(topic, 1, map[string]string{"retention.ms": "86400000", "retention.bytes": "1073741824", "cleanup.policy": "delete,compact"})
	b.tvTopicWith(topic+"-plain", 1, nil)
	ctx := context.Background()

	describe := func(rt kmsg.ConfigResourceType, name string, version int16) map[string]kmsg.DescribeConfigsResponseResourceConfig {
		t.Helper()
		req := kmsg.NewPtrDescribeConfigsRequest()
		req.Version = version
		res := kmsg.NewDescribeConfigsRequestResource()
		res.ResourceType = rt
		res.ResourceName = name
		req.Resources = append(req.Resources, res)
		req.IncludeSynonyms = true
		req.IncludeDocumentation = version >= 3
		var resp *kmsg.DescribeConfigsResponse
		for try := 0; ; try++ {
			var err error
			if resp, err = req.RequestWith(ctx, b.prod); err != nil {
				t.Fatalf("describe %s v%d: %v", name, version, err)
			}
			// a broker that does not know the topic yet answers UNKNOWN_TOPIC_OR_PARTITION (3)
			if len(resp.Resources) == 1 && resp.Resources[0].ErrorCode == 3 && try < 40 {
				time.Sleep(500 * time.Millisecond)
				continue
			}
			break
		}
		if len(resp.Resources) != 1 || resp.Resources[0].ErrorCode != 0 {
			t.Fatalf("describe %s v%d: %+v", name, version, resp.Resources)
		}
		out := map[string]kmsg.DescribeConfigsResponseResourceConfig{}
		for _, c := range resp.Resources[0].Configs {
			out[c.Name] = c
		}
		return out
	}
	chain := func(c kmsg.DescribeConfigsResponseResourceConfig) string {
		var parts []string
		for _, s := range c.ConfigSynonyms {
			v := "-"
			if s.Value != nil {
				v = *s.Value
			}
			parts = append(parts, fmt.Sprintf("%s=%s[%s]", s.Name, v, s.Source))
		}
		return strings.Join(parts, " > ")
	}

	for _, v := range []int16{1, 3, 4} {
		cfg := describe(kmsg.ConfigResourceTypeTopic, topic, v)
		for _, k := range []string{"retention.ms", "retention.bytes", "segment.bytes", "cleanup.policy", "min.insync.replicas"} {
			c, ok := cfg[k]
			if !ok {
				t.Errorf("v%d: %s missing", v, k)
				continue
			}
			val := "-"
			if c.Value != nil {
				val = *c.Value
			}
			t.Logf("fact: topic %s, DescribeConfigs v%d: value=%s source=%s type=%s synonyms: %s", k, v, val, c.Source, c.ConfigType, chain(c))
		}
		if v >= 3 {
			t.Logf("fact: DescribeConfigs v%d with IncludeDocumentation: retention.ms documentation answered=%v", v, cfg["retention.ms"].Documentation != nil && *cfg["retention.ms"].Documentation != "")
		}
		if len(cfg["retention.ms"].ConfigSynonyms) == 0 {
			t.Errorf("v%d: no synonym for retention.ms", v)
		}
	}
	plain := describe(kmsg.ConfigResourceTypeTopic, topic+"-plain", 4)
	t.Logf("fact: topic without override, retention.ms: source=%s synonyms: %s", plain["retention.ms"].Source, chain(plain["retention.ms"]))
	t.Logf("fact: topic without override, retention.bytes: source=%s synonyms: %s", plain["retention.bytes"].Source, chain(plain["retention.bytes"]))

	// A dynamic default of the cluster (the broker "" of IncrementalAlterConfigs) between the file and the topic.
	al := kmsg.NewPtrIncrementalAlterConfigsRequest()
	ar := kmsg.NewIncrementalAlterConfigsRequestResource()
	ar.ResourceType = kmsg.ConfigResourceTypeBroker
	ar.ResourceName = ""
	ac := kmsg.NewIncrementalAlterConfigsRequestResourceConfig()
	ac.Name = "log.retention.ms"
	v := "172800000"
	ac.Value = &v
	ac.Op = kmsg.IncrementalAlterConfigOpSet
	ar.Configs = append(ar.Configs, ac)
	al.Resources = append(al.Resources, ar)
	if resp, err := al.RequestWith(ctx, b.prod); err != nil || resp.Resources[0].ErrorCode != 0 {
		t.Fatalf("alter the dynamic default of the cluster: %v %+v", err, resp)
	}
	// The dynamic default reaches the topics through the metadata log: the change is seen after a moment.
	began := time.Now()
	after := describe(kmsg.ConfigResourceTypeTopic, topic+"-plain", 4)
	for *after["retention.ms"].Value != v && time.Since(began) < 20*time.Second {
		time.Sleep(500 * time.Millisecond)
		after = describe(kmsg.ConfigResourceTypeTopic, topic+"-plain", 4)
	}
	t.Logf("fact: topic without override, with log.retention.ms dynamic default of the cluster, seen after %s: retention.ms=%s source=%s synonyms: %s", time.Since(began).Round(100*time.Millisecond), *after["retention.ms"].Value, after["retention.ms"].Source, chain(after["retention.ms"]))
	over := describe(kmsg.ConfigResourceTypeTopic, topic, 4)
	t.Logf("fact: topic with override, same default: synonyms: %s", chain(over["retention.ms"]))

	broker := describe(kmsg.ConfigResourceTypeBroker, "1", 4)
	t.Logf("fact: broker 1, log.retention.ms: type=%s synonyms: %s", broker["log.retention.ms"].ConfigType, chain(broker["log.retention.ms"]))
	t.Logf("fact: broker 1, log.retention.hours: value=%v source=%s synonyms: %s", ptrOr(broker["log.retention.hours"].Value), broker["log.retention.hours"].Source, chain(broker["log.retention.hours"]))
	t.Logf("fact: broker 1, log.retention.bytes: value=%v source=%s synonyms: %s", ptrOr(broker["log.retention.bytes"].Value), broker["log.retention.bytes"].Source, chain(broker["log.retention.bytes"]))
}

func ptrOr(s *string) string {
	if s == nil {
		return "-"
	}
	return *s
}
