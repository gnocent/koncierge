package export

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"koncierge/internal/diag"
)

func TestElasticMetricbeatPartitionDocuments(t *testing.T) {
	lines := collectDocs(t, handFrame())
	partitions := byDataset(lines, "kafka.partition")
	if len(partitions) != 4 { // 2 + 1 + 1: a partition with no replica listed has the leader's
		t.Fatalf("%d partition documents, one per replica: 4 expected", len(partitions))
	}
	for _, l := range partitions {
		if l.Index != esStreamMetrics || l.ID != "" {
			t.Errorf("a partition document goes to %q with the _id %q", l.Index, l.ID)
		}
	}
	doc := func(id string) map[string]any {
		t.Helper()
		return only(t, id, pick(partitions, "kafka.partition", "kafka.partition.topic_broker_id", id))
	}

	// The leader replica holds its own size and takes the speed of production.
	expect(t, "orders/0 on 1", doc("0-orders-1"), map[string]any{
		"@timestamp": "2026-11-06T12:00:00Z", "event.module": "kafka", "event.dataset": "kafka.partition",
		"metricset.name": "partition", "metricset.period": 60000, "service.type": "kafka", "service.address": "h1:9092",
		"kafka.cluster.name": "prod", "kafka.cluster.id": "kid",
		"kafka.broker.id": 1, "kafka.broker.address": "h1:9092", "kafka.topic.name": "orders",
		"kafka.partition.id": 0, "kafka.partition.topic_id": "0-orders",
		"kafka.partition.offset.newest": 1000, "kafka.partition.offset.oldest": 10,
		"kafka.partition.partition.id": 0, "kafka.partition.partition.leader": 1, "kafka.partition.partition.replica": 1,
		"kafka.partition.partition.insync_replica": true, "kafka.partition.partition.is_leader": true,
		"kafka.partition.size_bytes": 1000, "kafka.partition.produce_rate": 7.5,
	})
	// A replica that follows: its own size, no rate, out of sync, a broker with no host has no address.
	expect(t, "orders/0 on 2", doc("0-orders-2"), map[string]any{
		"kafka.broker.id": 2, "kafka.broker.address": nil, "service.address": "h1:9092",
		"kafka.partition.partition.leader": 1, "kafka.partition.partition.replica": 2,
		"kafka.partition.partition.insync_replica": false, "kafka.partition.partition.is_leader": false,
		"kafka.partition.size_bytes": 1000, "kafka.partition.produce_rate": nil,
		"kafka.partition.offset.newest": 1000,
	})
	// No leader, nothing measured: what is Unknown is left out, and the lost broker is still addressed.
	expect(t, "orders/1 on 3", doc("1-orders-3"), map[string]any{
		"kafka.broker.id": 3, "kafka.broker.address": "h3:9092", "service.address": nil,
		"kafka.partition.partition.leader": -1, "kafka.partition.partition.is_leader": false,
		"kafka.partition.offset": nil, "kafka.partition.size_bytes": nil, "kafka.partition.produce_rate": nil,
	})
	// No replica listed: one document, for the leader, with only the oldest offset missing.
	expect(t, "idle/0", doc("0-idle-2"), map[string]any{
		"kafka.broker.id": 2, "kafka.partition.partition.is_leader": true,
		"kafka.partition.offset.newest": 0, "kafka.partition.offset.oldest": nil,
		"kafka.partition.size_bytes": nil, "kafka.partition.produce_rate": nil,
	})
}

func TestElasticMetricbeatConsumerGroupDocuments(t *testing.T) {
	positions := byDataset(collectDocs(t, handFrame()), "kafka.consumergroup")
	if len(positions) != 2 {
		t.Fatalf("%d consumergroup documents, one per group on a partition: 2 expected", len(positions))
	}
	expect(t, "g1 on orders/0", only(t, "g1", pick(positions, "kafka.consumergroup", "kafka.consumergroup.id", "g1")), map[string]any{
		"event.module": "kafka", "metricset.name": "consumergroup", "kafka.cluster.name": "prod",
		"kafka.topic.name": "orders", "kafka.partition.id": 0, "kafka.partition.topic_id": "0-orders",
		"kafka.consumergroup.topic": "orders", "kafka.consumergroup.partition": 0,
		"kafka.consumergroup.offset": 900, "kafka.consumergroup.consumer_lag": 100,
		"kafka.lag": nil, "kafka.broker": nil,
	})
	expect(t, "g2 on orders/0", only(t, "g2", pick(positions, "kafka.consumergroup", "kafka.consumergroup.id", "g2")), map[string]any{
		"kafka.consumergroup.offset": 5, "kafka.consumergroup.consumer_lag": nil,
	})
}

func TestElasticKonciergeLevels(t *testing.T) {
	lines := collectDocs(t, handFrame())
	metrics := func(dataset string) []esLine {
		var out []esLine
		for _, l := range byDataset(lines, dataset) {
			if l.Index != esStreamMetrics {
				t.Errorf("%s: a document goes to %q", dataset, l.Index)
			}
			out = append(out, l)
		}
		return out
	}

	expect(t, "cluster", only(t, "cluster", metrics("koncierge.cluster")), map[string]any{
		"event.module": "koncierge", "metricset.name": "cluster", "kafka.cluster.name": "prod", "kafka.cluster.id": "kid",
		"kafka.cluster.brokers_online": 2, "kafka.cluster.brokers_lost": 1, "kafka.cluster.topics": 2,
		"kafka.cluster.partitions": 3, "kafka.cluster.groups": 2,
		"kafka.cluster.problems.severe": 1, "kafka.cluster.problems.warn": 2, "kafka.cluster.problems.info": 3,
	})

	brokers := metrics("koncierge.broker")
	if len(brokers) != 3 {
		t.Fatalf("%d broker documents", len(brokers))
	}
	broker := func(id int) map[string]any {
		return only(t, fmt.Sprint("broker ", id), pick(brokers, "koncierge.broker", "kafka.broker.id", id))
	}
	expect(t, "broker 1", broker(1), map[string]any{
		"kafka.broker.rack": "a", "kafka.broker.host": "h1", "kafka.broker.address": "h1:9092", "kafka.broker.online": true,
		"kafka.broker.partitions": 2, "kafka.broker.leaders": 1,
		"kafka.broker.disk.used_bytes": 400, "kafka.broker.disk.total_bytes": 1000,
	})
	expect(t, "broker 2", broker(2), map[string]any{
		"kafka.broker.online": true, "kafka.broker.rack": nil, "kafka.broker.host": nil, "kafka.broker.disk": nil,
	})
	expect(t, "broker 3", broker(3), map[string]any{
		"kafka.broker.online": false, "kafka.broker.address": "h3:9092", "kafka.broker.disk": nil,
	})

	topics := metrics("koncierge.topic")
	expect(t, "topic orders", only(t, "orders", pick(topics, "koncierge.topic", "kafka.topic.name", "orders")), map[string]any{
		"kafka.topic.partitions": 2, "kafka.topic.size_bytes": 3000, "kafka.topic.produce_rate": 12.5, "kafka.topic.under_replicated": 1,
	})
	expect(t, "topic idle", only(t, "idle", pick(topics, "koncierge.topic", "kafka.topic.name", "idle")), map[string]any{
		"kafka.topic.size_bytes": 0, "kafka.topic.produce_rate": nil,
	})

	groups := metrics("koncierge.group")
	expect(t, "group g1", only(t, "g1", pick(groups, "koncierge.group", "kafka.consumergroup.id", "g1")), map[string]any{
		"kafka.consumergroup.state": "Stable", "kafka.consumergroup.members": 2, "kafka.consumergroup.lag_sum": 300,
		"kafka.consumergroup.consume_rate": 8, "kafka.lag.seconds_lower": 1.5, "kafka.lag.seconds_upper": 2.5,
	})
	expect(t, "group g2", only(t, "g2", pick(groups, "koncierge.group", "kafka.consumergroup.id", "g2")), map[string]any{
		"kafka.consumergroup.state": "Empty", "kafka.consumergroup.lag_sum": nil,
		"kafka.lag.seconds_lower": 4, "kafka.lag.seconds_upper": nil, // no end known
	})

	problems := metrics("koncierge.problem")
	expect(t, "problem broker_lost", only(t, "broker_lost", pick(problems, "koncierge.problem", "kafka.problem.id", "broker_lost:3")), map[string]any{
		"kafka.problem.kind": "broker_lost", "kafka.problem.severity": "severe", "kafka.problem.subject": "3",
		"kafka.problem.total": 1, "kafka.problem.since": "2026-11-06T11:00:00Z",
	})
	expect(t, "problem x", only(t, "x", pick(problems, "koncierge.problem", "kafka.problem.id", "x")), map[string]any{
		"kafka.problem.total": 2, "kafka.problem.subject": nil, "kafka.problem.since": nil,
	})
}

func TestElasticLagDocuments(t *testing.T) {
	lines := collectDocs(t, handFrame())
	lag := byDataset(lines, "koncierge.lag")
	if len(lag) != 4 {
		t.Fatalf("%d lag documents, one per group on a topic: 4 expected", len(lag))
	}
	for _, l := range lag {
		if l.Index != esStreamLag || l.ID != "" {
			t.Errorf("a lag document goes to %q with the _id %q", l.Index, l.ID)
		}
	}
	pair := func(group, topic string) map[string]any {
		t.Helper()
		for _, l := range lag {
			if g, _ := at(l.Doc, "kafka.consumergroup.id"); g == group {
				if tp, _ := at(l.Doc, "kafka.topic.name"); tp == topic {
					return l.Doc
				}
			}
		}
		t.Fatalf("no lag document for %s on %s", group, topic)
		return nil
	}

	expect(t, "g1 on orders", pair("g1", "orders"), map[string]any{
		"@timestamp": "2026-11-06T12:00:00Z", "event.module": "koncierge", "kafka.cluster.name": "prod", "kafka.cluster.id": "kid",
		"kafka.consumergroup.state": "Stable", "kafka.consumergroup.members": 2,
		"kafka.lag.offsets_sum": 300, "kafka.lag.seconds_lower": 1.5, "kafka.lag.seconds_upper": 2.5, "kafka.lag.method": "bracket",
		"kafka.lag.consume_rate": 8, "kafka.lag.produce_rate": 12.5, "kafka.lag.commit_before_log_start": false,
		"kafka.lag.retention_ms": 3_600_000,
	})
	// A delay with no known end, a commit before the start of the log, no retention, no reading of the speed.
	expect(t, "g2 on orders", pair("g2", "orders"), map[string]any{
		"kafka.consumergroup.state": "Empty", "kafka.consumergroup.members": 0,
		"kafka.lag.seconds_lower": 4, "kafka.lag.seconds_upper": nil, "kafka.lag.method": "bracket_open",
		"kafka.lag.commit_before_log_start": true, "kafka.lag.retention_ms": nil, "kafka.lag.consume_rate": nil,
	})
	// Caught up: no delay. The group left out of the frame has no state, and the topic no known speed.
	expect(t, "g3 on idle", pair("g3", "idle"), map[string]any{
		"kafka.lag.offsets_sum": 0, "kafka.lag.seconds_lower": 0, "kafka.lag.seconds_upper": 0, "kafka.lag.method": "bracket",
		"kafka.consumergroup.state": nil, "kafka.lag.produce_rate": nil, "kafka.lag.consume_rate": 0,
	})
	// Nothing known: nothing written.
	expect(t, "g1 on idle", pair("g1", "idle"), map[string]any{
		"kafka.lag.offsets_sum": nil, "kafka.lag.seconds_lower": nil, "kafka.lag.method": nil, "kafka.lag.consume_rate": nil,
	})
}

func TestElasticEventDocument(t *testing.T) {
	at := time.Date(2026, 11, 6, 9, 30, 0, 0, time.FixedZone("x", 3600))
	id, doc := esEventDoc(&Event{
		Cluster: "prod", ID: "alert:abc:open", At: at, Source: SourceAlert, Type: "open", Severity: "severe",
		Subject: "g1", Message: "Group g1 is late", Link: "/clusters/prod/alerts",
		Fields: map[string]string{"group": "g1", "a.b": "c", "": "dropped"},
	})
	if id != "alert:abc:open" {
		t.Errorf("_id %q", id)
	}
	expect(t, "event", roundTrip(t, doc), map[string]any{
		"@timestamp": "2026-11-06T08:30:00Z", "event.dataset": "koncierge.event", "event.kind": "event", "event.module": "koncierge",
		"event.id": "alert:abc:open", "event.type": "open", "event.severity": "severe", "event.category": "alert",
		"message": "Group g1 is late", "kafka.cluster.name": "prod", "url.path": "/clusters/prod/alerts",
		"koncierge.subject": "g1", "koncierge.group": "g1", "koncierge.a_b": "c", "koncierge.": nil,
	})
	_, bare := esEventDoc(&Event{Cluster: "prod", ID: "h1", At: at, Message: "m"})
	expect(t, "bare event", roundTrip(t, bare), map[string]any{"url": nil, "koncierge": nil, "event.type": nil, "event.category": nil})
}

// Every document of every level is told apart from the others of its period by
// its dimensions, the several clusters of one send included; a document that
// shared them would be refused with a 409 and be taken for a duplicate.
func TestElasticDocumentsHaveTheirOwnDimensions(t *testing.T) {
	for what, f := range map[string]Frame{"hand": handFrame(), "built": withPeriod(Build(fixture(), 1_000_000))} {
		other := f
		other.Cluster = "other"
		seen := map[string]string{}
		for _, l := range append(collectDocs(t, f), collectDocs(t, other)...) {
			dims := esMetricsDimensions
			if l.Index == esStreamLag {
				dims = esLagDimensions
			}
			var key []string
			for _, d := range dims {
				if v, ok := at(l.Doc, d); ok {
					key = append(key, fmt.Sprintf("%s=%v", d, v))
				}
			}
			k := l.Index + " " + strings.Join(key, " ")
			if len(key) < 2 {
				t.Errorf("%s: a document with the dimensions %q", what, k)
			}
			if prev, dup := seen[k]; dup {
				t.Errorf("%s: two documents share the dimensions %q (%s)", what, k, prev)
			}
			seen[k] = what
		}
	}
}

func withPeriod(f Frame) Frame {
	f.Period = time.Minute
	return f
}

// mappingField gives the field at a path of a mapping, nil when the mapping does
// not know it.
func mappingField(mapping map[string]any, path string) map[string]any {
	props, _ := mapping["properties"].(map[string]any)
	parts := strings.Split(path, ".")
	for i, p := range parts {
		field, ok := props[p].(map[string]any)
		if !ok {
			return nil
		}
		if i == len(parts)-1 {
			return field
		}
		if props, ok = field["properties"].(map[string]any); !ok {
			return nil
		}
	}
	return nil
}

// mappingType gives the type of the field at a path of a mapping, "" when the
// mapping does not know it.
func mappingType(mapping map[string]any, path string) string {
	field := mappingField(mapping, path)
	if typ, ok := field["type"].(string); ok {
		return typ
	}
	if field != nil {
		return "object"
	}
	return ""
}

// Every field of every document is in the mapping of its stream with a type that
// takes its value: a mistake of a name or of a unit would otherwise be taken by
// the dynamic mapping, or refused at the first send.
func TestElasticDocumentsFitTheirMappings(t *testing.T) {
	mappings := map[string]map[string]any{esStreamMetrics: esMetricsMapping(), esStreamLag: esLagMapping(), esStreamEvents: esEventsMapping()}
	var lines []esLine
	for _, f := range []Frame{handFrame(), withPeriod(Build(fixture(), 1_000_000))} {
		lines = append(lines, collectDocs(t, f)...)
	}
	_, ev := esEventDoc(&Event{Cluster: "prod", ID: "e", At: at0, Source: SourceAudit, Type: "t", Severity: "info", Subject: "s", Message: "m", Link: "/x", Fields: map[string]string{"k": "v"}})
	lines = append(lines, esLine{Index: esStreamEvents, Doc: roundTrip(t, ev)})

	var walk func(l esLine, prefix string, v any)
	walk = func(l esLine, prefix string, v any) {
		if m, ok := v.(map[string]any); ok {
			for k, child := range m {
				p := k
				if prefix != "" {
					p = prefix + "." + k
				}
				walk(l, p, child)
			}
			return
		}
		typ := mappingType(mappings[l.Index], prefix)
		if typ == "" && l.Index == esStreamEvents && strings.HasPrefix(prefix, "koncierge.") {
			typ = "keyword" // the fields of an event, which the dynamic template makes keywords
		}
		ok := false
		switch v.(type) {
		case float64:
			ok = typ == "long" || typ == "integer" || typ == "double"
		case string:
			ok = typ == "keyword" || typ == "date" || typ == "match_only_text"
		case bool:
			ok = typ == "boolean"
		}
		if !ok {
			t.Errorf("%s: %s = %v (%T) does not fit the mapping type %q", l.Index, prefix, v, v, typ)
		}
	}
	for _, l := range lines {
		walk(l, "", l.Doc)
	}
}

// The frame of a cluster that was never read, or that cannot be read now, holds
// the cluster level only: the problems, and no count of what it cannot see.
func TestElasticClusterLevelOfAClusterThatCannotBeRead(t *testing.T) {
	f := Unread("prod", "Production", []diag.Issue{
		{ID: diag.KindCollectionFailed, Kind: diag.KindCollectionFailed, Severity: diag.Severe, Subject: "deadline", Since: at0.UnixMilli()},
	})
	f.Period = time.Minute
	docs := collectDocs(t, f)
	if len(docs) != 2 {
		t.Fatalf("%d documents, the cluster and its problem expected", len(docs))
	}
	expect(t, "cluster", only(t, "cluster", byDataset(docs, "koncierge.cluster")), map[string]any{
		"kafka.cluster.name": "prod", "kafka.cluster.problems.severe": 1, "kafka.cluster.problems.warn": 0,
		"kafka.cluster.brokers_online": nil, "kafka.cluster.brokers_lost": nil, "kafka.cluster.topics": nil,
		"kafka.cluster.partitions": nil, "kafka.cluster.groups": nil,
	})
	expect(t, "problem", only(t, "problem", byDataset(docs, "koncierge.problem")), map[string]any{
		"kafka.problem.id": diag.KindCollectionFailed, "kafka.problem.severity": "severe", "kafka.problem.subject": "deadline",
	})

	// A frame of the reading that is old: the counts are not Unknown unless it said so.
	g := handFrame()
	g.Totals = Totals{BrokersOnline: Unknown, BrokersLost: Unknown, Topics: Unknown, Partitions: Unknown, Groups: Unknown, Severe: 1}
	g.Brokers, g.Topics, g.Groups, g.Pairs, g.Partitions, g.Positions = nil, nil, nil, nil, nil, nil
	expect(t, "light cluster", only(t, "light cluster", byDataset(collectDocs(t, g), "koncierge.cluster")), map[string]any{
		"kafka.cluster.brokers_online": nil, "kafka.cluster.topics": nil, "kafka.cluster.problems.severe": 1,
	})
	h := handFrame()
	expect(t, "cluster", only(t, "cluster", byDataset(collectDocs(t, h), "koncierge.cluster")), map[string]any{
		"kafka.cluster.brokers_online": 2, "kafka.cluster.brokers_lost": 1, "kafka.cluster.topics": 2, "kafka.cluster.partitions": 3, "kafka.cluster.groups": 2,
	})
}
