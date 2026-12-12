package clusters

import (
	"context"
	"strings"

	"koncierge/internal/source"
)

// ConfigBrokerLevel is the source given to a value that the collection holds of the brokers (their configuration, read
// with the topology): it is the one that applies, whatever level of the broker sets it, and the collection does not say
// which. It is not a source of Kafka's.
const ConfigBrokerLevel = "BROKER_LEVEL"

// brokerNames gives, for a setting of a topic, the names a broker holds the value that applies without the override
// of the topic under, in the order Kafka reads them (the first that is set wins: retention.ms, then the minutes, then
// the hours, which always have a value). DescribeConfigs gives no chain for retention.ms (measured on 3.9.2 and
// 4.4.0), so the plan of a return to the default looks for the value here.
var brokerNames = map[string][]string{
	"retention.ms":        {"log.retention.ms", "log.retention.minutes", "log.retention.hours"},
	"retention.bytes":     {"log.retention.bytes"},
	"segment.bytes":       {"log.segment.bytes"},
	"max.message.bytes":   {"message.max.bytes"},
	"min.insync.replicas": {"min.insync.replicas"},
}

// brokerLevelOf gives what a setting of a topic becomes when its override goes, from the configuration of the
// brokers that the collection holds. Nothing when it is not collected or when the brokers do not agree (the
// value then depends on the partition: it is not guessed).
func brokerLevelOf(topo *source.Topology, key string) *configBecomes {
	names := brokerNames[key]
	if len(names) == 0 || topo == nil {
		return nil
	}
	var found *configBecomes
	for _, b := range topo.Brokers {
		if b.Config == nil {
			continue
		}
		var mine *configBecomes
		for _, name := range names {
			if v := strings.TrimSpace(b.Config[name]); v != "" {
				mine = &configBecomes{Value: v, Key: name, Source: ConfigBrokerLevel}
				break
			}
		}
		switch {
		case mine == nil:
			return nil // a broker that sets none of the names: the collection does not hold the whole
		case found == nil:
			found = mine
		case *found != *mine:
			return nil
		}
	}
	return found
}

// brokerLevelRead reads the same from one broker of the cluster, in the budget of a reading: the one that the
// collection lacks. It gives the source Kafka names; nothing when the broker does not answer or says none.
func (c *Cluster) brokerLevelRead(ctx context.Context, topo *source.Topology, key string) *configBecomes {
	names := brokerNames[key]
	if len(names) == 0 || topo == nil || len(topo.Brokers) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, readBudget)
	defer cancel()
	entries, err := c.src.BrokerConfig(ctx, topo.Brokers[0].ID)
	if err != nil {
		return nil
	}
	byKey := make(map[string]source.ConfigEntry, len(entries))
	for _, e := range entries {
		byKey[e.Key] = e
	}
	for _, name := range names {
		if e, ok := byKey[name]; ok && !e.Sensitive && strings.TrimSpace(e.Value) != "" {
			return &configBecomes{Value: e.Value, Key: name, Source: e.Source}
		}
	}
	return nil
}
