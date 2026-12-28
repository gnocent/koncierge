package sim

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/source"
)

// What every simulated broker holds of secrets and of key stores: texts that a test looks for wherever they must not be.
const (
	SimSecret             = "witness-secret-sim"
	SimKeystore           = "/etc/kafka/witness-path/broker.keystore.jks"
	SimTruststore         = "/etc/kafka/witness-path/broker.truststore.jks"
	SimListenerTruststore = "/etc/kafka/witness-path/replication.truststore.jks"
)

// brokerSetting is one setting of the documentation of the brokers: its type as Kafka names it, its default ("" for none)
// and whether it takes a restart.
type brokerSetting struct {
	key, typ, def string
	readOnly      bool
}

var brokerDocByKey = func() map[string]brokerSetting {
	m := make(map[string]brokerSetting, len(brokerDoc))
	for _, s := range brokerDoc {
		m[s.key] = s
	}
	return m
}()

// secretKey says whether Kafka calls the value sensitive, under a listener prefix too.
func secretKey(key string) bool {
	return brokerDocByKey[key].typ == "PASSWORD" || strings.HasSuffix(key, ".password") || strings.HasSuffix(key, "jaas.config")
}

// set writes a key of the configuration of a broker. Secrets and paths of key stores stay apart: the collection does not
// follow them.
func (b *broker) set(key, value string) {
	if source.Kind(key, secretKey(key)) == source.KindOrdinary {
		b.config[key] = value
		return
	}
	if b.apart == nil {
		b.apart = map[string]string{}
	}
	b.apart[key] = value
}

func (b *broker) pose() {
	b.set("ssl.keystore.password", SimSecret)
	// the id is in the file of a broker; the collection does not follow it
	b.apart["node.id"] = strconv.Itoa(int(b.id))
	b.set("ssl.keystore.location", SimKeystore)
	b.set("ssl.truststore.location", SimTruststore)
	b.set("listener.name.replication.ssl.truststore.location", SimListenerTruststore)
}

// BrokerConfig lists the whole configuration of a broker, as DescribeConfigs does.
func (c *Cluster) BrokerConfig(_ context.Context, id int32) ([]source.ConfigEntry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.byID[id]
	if b == nil {
		return nil, fmt.Errorf("sim: no broker %d", id)
	}
	return b.settings(true), nil
}

// settings is every documented setting at its default or at what was set, and no value for a secret. The types are only
// said when the broker is asked for them, as is a chain of one origin.
func (b *broker) settings(full bool) []source.ConfigEntry {
	out := make([]source.ConfigEntry, 0, len(brokerDoc))
	add := func(key string) {
		doc, known := brokerDocByKey[key]
		e := source.ConfigEntry{Key: key, Value: doc.def, Source: source.ConfigDefault, ReadOnly: doc.readOnly, Sensitive: secretKey(key)}
		v, set := b.config[key]
		if !set {
			v, set = b.apart[key]
		}
		if set {
			e.Value, e.Source = v, source.ConfigStaticBroker
			if slices.Contains(source.ThrottleKeys[:2], key) {
				e.Source = source.ConfigDynamicBroker // a throttle is set on the broker, never in its file
			}
		}
		if full {
			e.Type = doc.typ
		}
		if full || (set && known) {
			if set {
				e.Synonyms = append(e.Synonyms, source.ConfigSynonym{Name: key, Value: v, Source: e.Source})
			}
			if known {
				e.Synonyms = append(e.Synonyms, source.ConfigSynonym{Name: key, Value: doc.def, Source: source.ConfigDefault})
			}
		}
		if e.Sensitive {
			e.Value = ""
			for i := range e.Synonyms {
				e.Synonyms[i].Value = ""
			}
		}
		out = append(out, e)
	}
	for _, s := range brokerDoc {
		add(s.key)
	}
	for _, keys := range []map[string]string{b.config, b.apart} {
		for key := range keys {
			if _, ok := brokerDocByKey[key]; !ok {
				add(key)
			}
		}
	}
	source.SortConfig(out)
	return out
}
