package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"koncierge/internal/source"
)

// noChain is a source that answers as the real Kafka does for retention.ms: with an override, the chain holds the override
// alone (measured on 3.9.2 and 4.4.0). A broker that does not answer is told by down.
type noChain struct {
	source.Source
	down bool
	// brokers changes the configuration of the brokers of the topology (a copy): nil leaves it.
	brokers func(brokers []source.Broker)
}

func (n noChain) Topology(ctx context.Context) (*source.Topology, error) {
	topo, err := n.Source.Topology(ctx)
	if err != nil || n.brokers == nil {
		return topo, err
	}
	cp := *topo
	cp.Brokers = slices.Clone(topo.Brokers)
	n.brokers(cp.Brokers)
	return &cp, nil
}

func (n noChain) TopicConfig(ctx context.Context, topic string) ([]source.ConfigEntry, error) {
	entries, err := n.Source.TopicConfig(ctx, topic)
	for i := range entries {
		if entries[i].Key == "retention.ms" && len(entries[i].Synonyms) > 1 {
			entries[i].Synonyms = entries[i].Synonyms[:1]
		}
	}
	return entries, err
}

func (n noChain) BrokerConfig(ctx context.Context, id int32) ([]source.ConfigEntry, error) {
	if n.down {
		return nil, errors.New("no answer")
	}
	return n.Source.BrokerConfig(ctx, id)
}

// bare leaves the brokers without a configuration, as a collection that did not read it.
func bare(brokers []source.Broker) {
	for i := range brokers {
		brokers[i].Config = nil
	}
}

func becomesOfBack(t *testing.T, r *rig) (configChange, planIn) {
	t.Helper()
	p := r.plan(actionBody{Kind: actTopicConfig, Topic: "orders", Config: map[string]*string{"retention.ms": nil}})
	var moves []configChange
	if err := json.Unmarshal(p.Before, &moves); err != nil || len(moves) != 1 {
		t.Fatalf("before: %s %v", p.Before, err)
	}
	return moves[0], p
}

// A return to the default on a Kafka that gives no chain for retention.ms: the value of the brokers, collected first, else
// read for the preview; the warning of a shorter retention goes as ever; a value that stays unknown is said so.
func TestConfigBackToTheDefaultWithoutAChain(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(1)
	r.c.src = noChain{Source: r.c.src}
	month := "2592000000"
	r.apply(actionBody{Kind: actTopicConfig, Topic: "orders", Config: map[string]*string{"retention.ms": &month}})

	// Collected: the file of the brokers says 168 hours.
	m, p := becomesOfBack(t, r)
	if b := m.Becomes; b == nil || b.Key != "log.retention.hours" || b.Value != "168" || b.Source != ConfigBrokerLevel || b.Readable == nil || m.BecomesUnread {
		t.Errorf("collected: %+v", m)
	}
	if !p.warns("retention_shorter") {
		t.Errorf("a month back to a week is shorter: %+v", p)
	}
	if m.BeforeReadable == nil || m.BeforeReadable.Kind != "duration" || m.AfterReadable != nil {
		t.Errorf("readable: %+v", m)
	}

	// Not collected: read from a broker, with the source it names.
	r.c.src = noChain{Source: r.c.src.(noChain).Source, brokers: bare}
	m, p = becomesOfBack(t, r)
	if b := m.Becomes; b == nil || b.Key != "log.retention.hours" || b.Value != "168" || b.Source != source.ConfigStaticBroker || m.BecomesUnread {
		t.Errorf("read: %+v", m)
	}
	if !p.warns("retention_shorter") {
		t.Errorf("a month back to a week is shorter, read: %+v", p)
	}

	// Neither collected nor read: the plan says that the value is not known, and does not warn.
	r.c.src = noChain{Source: r.c.src.(noChain).Source, brokers: bare, down: true}
	m, p = becomesOfBack(t, r)
	if m.Becomes != nil || !m.BecomesUnread || p.warns("retention_shorter") {
		t.Errorf("unknown: %+v %+v", m, p)
	}
}

// Brokers that do not agree on what applies are not guessed: the value is said unknown.
func TestConfigBackToTheDefaultBrokersDisagree(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(1)
	r.c.src = noChain{Source: r.c.src, brokers: func(brokers []source.Broker) {
		brokers[0].Config = map[string]string{"log.retention.hours": "24"}
	}, down: true}
	month := "2592000000"
	r.apply(actionBody{Kind: actTopicConfig, Topic: "orders", Config: map[string]*string{"retention.ms": &month}})
	if m, _ := becomesOfBack(t, r); m.Becomes != nil || !m.BecomesUnread {
		t.Errorf("disagree: %+v", m)
	}
}
