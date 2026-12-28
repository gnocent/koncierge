package clusters

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/twmb/franz-go/pkg/kerr"

	"koncierge/internal/api"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// registerConfigRoutes adds the routes that give the whole configuration of a topic and of a broker, and the gaps between brokers.
func registerConfigRoutes(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/topics/{name}/config", api.Reader, h.topicConfig)
	// A literal segment next to {broker}: the mux prefers it, and it holds no cluster call (config_peers.go).
	s.Handle("GET /api/v1/clusters/{id}/brokers/config-gaps", api.Reader, h.configGaps)
	s.Handle("GET /api/v1/clusters/{id}/brokers/{broker}/settings", api.Reader, h.brokerSettings)
}

// configItem is one entry of the answer: what Kafka says of the key (with its type and the chain of its
// synonyms), the form to show (Readable), the default of Kafka and what would apply without the override.
type configItem struct {
	Key       string       `json:"key"`
	Value     string       `json:"value"`
	Source    string       `json:"source"`
	Sensitive bool         `json:"sensitive,omitempty"`
	Type      string       `json:"type,omitempty"`
	Readable  *Readable    `json:"readable,omitempty"`
	Synonyms  []configLink `json:"synonyms,omitempty"`
	// Default is the link of the chain that comes from the defaults of Kafka (the broker's name for a topic
	// setting, in the unit it has: log.retention.hours is in hours). Absent when Kafka does not say.
	Default *configLink `json:"default,omitempty"`
	// Inherited is the link that would apply if the override of this entry were removed: only for an entry that
	// is set on the topic (or dynamically on the broker).
	Inherited *configLink `json:"inherited,omitempty"`
	// Effect is what the setting does on this topic (config_effects.go): absent for a key that is not judged, or
	// when what it takes is not measured.
	Effect *ConfigEffect `json:"effect,omitempty"`
}

// configLink is one link of the chain with its readable form, computed from the name it is read under.
type configLink struct {
	source.ConfigSynonym
	Readable *Readable `json:"readable,omitempty"`
}

// configAnswer is the route's answer. StaleAt and Reason are set when the cluster could not be read: the
// entries are then what the collection knows, dated StaleAt (ms: when the configuration was read, or the
// capture that holds it when the source does not say; absent when nothing was ever read).
type configAnswer struct {
	Items   []configItem `json:"items"`
	StaleAt int64        `json:"stale_at,omitempty"`
	// Reason is "unreachable" (no answer, or an error of the cluster) or "denied" (the principal of Koncierge
	// has not the right Right, which is DescribeConfigs).
	Reason string `json:"reason,omitempty"`
	Right  string `json:"right,omitempty"`
}

// withOrigins turns the entries into the items of the answer: the readable forms, the default and the inherited
// value that the synonyms tell.
func withOrigins(entries []source.ConfigEntry) []configItem {
	out := make([]configItem, len(entries))
	for i, e := range entries {
		it := configItem{Key: e.Key, Value: e.Value, Source: e.Source, Sensitive: e.Sensitive, Type: e.Type}
		it.Readable = readableValue(e.Key, e.Type, e.Value, e.Sensitive)
		for _, sy := range e.Synonyms {
			it.Synonyms = append(it.Synonyms, configLink{sy, readableValue(sy.Name, e.Type, sy.Value, e.Sensitive)})
		}
		for j := len(it.Synonyms) - 1; j >= 0; j-- {
			if it.Synonyms[j].Source == source.ConfigDefault {
				d := it.Synonyms[j]
				it.Default = &d
				break
			}
		}
		if it.Default == nil && e.Source == source.ConfigDefault {
			// Kafka gives no chain for a topic setting that nothing sets (retention.ms, measured on 3.9.2
			// and 4.4.0): the value it reports is the default.
			it.Default = &configLink{ConfigSynonym: source.ConfigSynonym{Name: e.Key, Value: e.Value, Source: e.Source}, Readable: it.Readable}
		}
		if (e.Source == source.ConfigDynamicTopic || e.Source == "DYNAMIC_BROKER_CONFIG") && len(it.Synonyms) > 1 && it.Synonyms[0].Source == e.Source {
			n := it.Synonyms[1]
			it.Inherited = &n
		}
		out[i] = it
	}
	return out
}

// configFailure says why a configuration could not be read.
func configFailure(err error) (reason, right string) {
	if errors.Is(err, kerr.TopicAuthorizationFailed) || errors.Is(err, kerr.ClusterAuthorizationFailed) {
		return "denied", "DescribeConfigs"
	}
	return "unreachable", ""
}

// topicConfig lists the whole configuration of a topic as the cluster gives it now, bounded by the budget of
// the route. When the cluster does not answer or refuses, the answer is still 200: what the collection knows of
// the topic, dated, and the reason. A date in the past only knows the keys set on the topic, which the topic
// route gives.
func (h *handlers) topicConfig(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if !h.knownTopic(w, r, c, name) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), readBudget)
	defer cancel()
	entries, err := c.src.TopicConfig(ctx, name)
	if err != nil {
		reason, right := configFailure(err)
		a := configAnswer{Reason: reason, Right: right, Items: []configItem{}}
		if topo := c.coll.Latest().Topology; topo != nil {
			if tp := topo.Topic(name); tp != nil && !tp.ConfigUnread {
				a.Items, a.StaleAt = withOrigins(collectedTopicConfig(tp)), cmp.Or(tp.ConfigAt, topo.At)
			}
		}
		c.setEffects(r.Context(), name, a.Items)
		api.WriteJSON(w, http.StatusOK, a)
		return
	}
	items := withOrigins(entries)
	c.setEffects(r.Context(), name, items)
	api.WriteJSON(w, http.StatusOK, configAnswer{Items: items})
}

// setEffects says on each item what it does on the topic as the last collection measured it.
func (c *Cluster) setEffects(ctx context.Context, name string, items []configItem) {
	snap := c.coll.Latest()
	if snap.Topology == nil {
		return
	}
	tp := snap.Topology.Topic(name)
	if tp == nil {
		return
	}
	in := effectInput{Partitions: len(tp.Partitions), Erase: !isCompacted(tp)}
	for i, p := range tp.Partitions {
		if i == 0 || len(p.Replicas) < in.Replicas {
			in.Replicas = len(p.Replicas)
		}
	}
	for _, it := range items {
		if it.Key == "cleanup.policy" {
			in.Erase = strings.Contains(it.Value, "delete")
		}
	}
	if snap.Offsets != nil {
		in.Retention = c.effectiveRetentionOf(ctx, snap.Topology, tp, &snap)
	}
	v := &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap}
	if d, err := c.input(ctx, v); err != nil {
		c.log.Warn("topic config: the readers could not be judged", "cluster", c.Cfg.ID, "err", err)
	} else {
		in.Eaten = eatenReader(d.Lags, name)
	}
	for i := range items {
		items[i].Effect = configEffect(items[i].Key, items[i].Value, in)
	}
}

// eatenReader is the reader of the topic that the retention has caught up with or is about to, the furthest behind
// first; nil without one.
func eatenReader(lags []diag.GroupLag, topic string) *effectReader {
	var out *effectReader
	for _, l := range lags {
		if l.Topic != topic || !diag.AtRisk(l) {
			continue
		}
		var behind int64
		if l.Behind != nil {
			behind = l.Behind.Age()
		}
		if out == nil || behind > out.BehindMs {
			out = &effectReader{Group: l.Group, BehindMs: behind}
		}
	}
	return out
}

// collectedTopicConfig is what the collection keeps of a topic's configuration: the keys set on it, then the
// effective values it follows (min ISR, retention and sizes), whose source it does not know.
func collectedTopicConfig(tp *source.Topic) []source.ConfigEntry {
	var out []source.ConfigEntry
	for k, v := range tp.Config {
		out = append(out, source.ConfigEntry{Key: k, Value: v, Source: source.ConfigDynamicTopic})
	}
	add := func(key string, v int64, known bool) {
		if _, set := tp.Config[key]; known && !set {
			out = append(out, source.ConfigEntry{Key: key, Value: strconv.FormatInt(v, 10)})
		}
	}
	add("min.insync.replicas", int64(tp.MinISR), tp.MinISR != 0)
	add("retention.ms", tp.RetentionMs, tp.RetentionMs != 0)
	add("retention.bytes", tp.RetentionBytes, tp.RetentionBytes != 0)
	add("segment.bytes", tp.SegmentBytes, tp.SegmentBytes != 0)
	add("max.message.bytes", tp.MaxMessageBytes, tp.MaxMessageBytes != 0)
	source.SortConfig(out)
	return out
}
