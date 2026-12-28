package clusters

import (
	"cmp"
	"context"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

type configAnswerJSON struct {
	Items []struct {
		Key       string                 `json:"key"`
		Value     string                 `json:"value"`
		Source    string                 `json:"source"`
		Type      string                 `json:"type"`
		Synonyms  []source.ConfigSynonym `json:"synonyms"`
		Default   *source.ConfigSynonym  `json:"default"`
		Inherited *source.ConfigSynonym  `json:"inherited"`
	} `json:"items"`
	StaleAt int64  `json:"stale_at"`
	Reason  string `json:"reason"`
	Right   string `json:"right"`
}

// noRightToConfig is a source whose configurations the principal may not read.
type noRightToConfig struct{ source.Source }

func (noRightToConfig) TopicConfig(context.Context, string) ([]source.ConfigEntry, error) {
	return nil, kerr.TopicAuthorizationFailed
}

func (noRightToConfig) BrokerConfig(context.Context, int32) ([]source.ConfigEntry, error) {
	return nil, kerr.ClusterAuthorizationFailed
}

// The route gives the type, the chain, the default of Kafka and what would apply without the override.
func TestTopicConfigRouteGivesTheOriginOfEachValue(t *testing.T) {
	r := newRig(t)
	r.run(1)
	var cfg configAnswerJSON
	if status := r.get("/api/v1/clusters/demo/topics/audit-log/config", &cfg); status != 200 || cfg.Reason != "" || cfg.StaleAt != 0 {
		t.Fatalf("%d %+v", status, cfg)
	}
	by := map[string]int{}
	for i, it := range cfg.Items {
		by[it.Key] = i
	}
	clean := cfg.Items[by["cleanup.policy"]] // set on the topic
	if clean.Source != source.ConfigDynamicTopic || clean.Type != "LIST" || clean.Inherited == nil || clean.Inherited.Name != "log.cleanup.policy" || clean.Inherited.Value != "delete" {
		t.Errorf("cleanup.policy: %+v", clean)
	}
	if clean.Default == nil || clean.Default.Source != source.ConfigDefault {
		t.Errorf("cleanup.policy default: %+v", clean.Default)
	}
	ret := cfg.Items[by["retention.ms"]] // not set: the file of the broker, then the default
	if ret.Inherited != nil || ret.Default == nil || ret.Default.Value != "604800000" || len(ret.Synonyms) != 2 {
		t.Errorf("retention.ms: %+v", ret)
	}
}

// The route says what a setting does on the topic, from the live values and from those of the collection; a key
// that is not judged says nothing.
func TestTopicConfigRouteSaysTheEffectOfTheSettings(t *testing.T) {
	r := newRig(t)
	r.run(1)
	path := "/api/v1/clusters/demo/topics/audit-log/config"
	for _, refused := range []bool{false, true} {
		if refused {
			r.c.src = noRightToConfig{r.c.src}
		}
		var cfg struct {
			Items []configItem `json:"items"`
		}
		if status := r.get(path, &cfg); status != 200 {
			t.Fatal(status)
		}
		effects := map[string]*ConfigEffect{}
		for _, it := range cfg.Items {
			effects[it.Key] = it.Effect
		}
		if e := effects["min.insync.replicas"]; e == nil || e.Code != "may_stop" && e.Code != "none_may_stop" && e.Code != "one_copy" {
			t.Errorf("refused %v: min.insync.replicas: %+v", refused, e)
		}
		if effects["cleanup.policy"] != nil {
			t.Errorf("refused %v: cleanup.policy is not judged: %+v", refused, effects["cleanup.policy"])
		}
	}
}

// The reader the settings name is the one of the topic that the retention catches, the furthest behind.
func TestTopicConfigRouteNamesTheReaderAtTheEnd(t *testing.T) {
	lag := func(group, topic string, age int64) diag.GroupLag {
		return diag.GroupLag{Group: group, Topic: topic, Lag: 10, Retention: 100_000, Behind: &diag.Behind{Est: age}}
	}
	lags := []diag.GroupLag{lag("fresh", "t", 1_000), lag("old", "t", 90_000), lag("older", "t", 99_000), lag("elsewhere", "u", 100_000)}
	if got := eatenReader(lags, "t"); got == nil || got.Group != "older" || got.BehindMs != lags[2].Behind.Age() {
		t.Errorf("eaten: %+v", got)
	}
	if got := eatenReader(lags[:1], "t"); got != nil {
		t.Errorf("a reader up to date: %+v", got)
	}
}

// A cluster that says nothing within the budget, or that refuses the right, gives 200 with the reason and what
// the collection knows, dated; never a 502.
func TestTopicConfigRouteAnswersWithTheCollectionWhenTheClusterDoesNot(t *testing.T) {
	shortBudget(t, 300*time.Millisecond)
	r := newRig(t)
	r.run(1)
	topo := r.c.coll.Latest().Topology
	var withCfg *source.Topic
	for i := range topo.Topics {
		if tp := &topo.Topics[i]; len(tp.Config) > 0 {
			withCfg = tp
			break
		}
	}
	if withCfg == nil {
		t.Fatal("no topic with a configuration in the collection")
	}
	path := "/api/v1/clusters/demo/topics/" + withCfg.Name + "/config"

	r.c.src = blocking{r.c.src}
	began := time.Now()
	var cfg configAnswerJSON
	if status := r.get(path, &cfg); status != 200 || cfg.Reason != "unreachable" || cfg.StaleAt != cmp.Or(withCfg.ConfigAt, topo.At) || len(cfg.Items) == 0 {
		t.Fatalf("a cluster that says nothing: %d %+v", status, cfg)
	}
	if took := time.Since(began); took > 3*time.Second {
		t.Errorf("took %s, the budget is 300 ms", took)
	}
	for _, it := range cfg.Items {
		if it.Key == "min.insync.replicas" && it.Value != "2" {
			t.Errorf("the min ISR of the collection: %+v", it)
		}
	}

	r.c.src = noRightToConfig{r.c.src}
	cfg = configAnswerJSON{}
	if status := r.get(path, &cfg); status != 200 || cfg.Reason != "denied" || cfg.Right != "DescribeConfigs" || len(cfg.Items) == 0 {
		t.Fatalf("a refused right: %d %+v", status, cfg)
	}
}

// A setting that nothing sets and for which Kafka gives no chain (retention.ms, measured at the bench) has its own
// value as the default; an override whose chain stops at itself has no inherited value.
func TestOriginsWhenKafkaGivesNoChain(t *testing.T) {
	items := withOrigins([]source.ConfigEntry{
		{Key: "retention.ms", Value: "604800000", Source: source.ConfigDefault, Type: "LONG"},
		{Key: "retention.ms", Value: "86400000", Source: source.ConfigDynamicTopic, Type: "LONG",
			Synonyms: []source.ConfigSynonym{{Name: "retention.ms", Value: "86400000", Source: source.ConfigDynamicTopic}}},
	})
	if d := items[0].Default; d == nil || d.Value != "604800000" || d.Readable == nil || *d.Readable.Value != 604800000 || items[0].Inherited != nil {
		t.Errorf("a default: %+v", items[0])
	}
	if items[1].Default != nil || items[1].Inherited != nil {
		t.Errorf("an override with no chain: %+v", items[1])
	}
}
