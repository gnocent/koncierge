package connect

import (
	"slices"
	"testing"
)

func sink(connect, name string, cfg map[string]string) Entry {
	return Entry{Connect: connect, Connector: Connector{Name: name, Type: Sink, Config: cfg}}
}

func codesOf(rs []Risk) []string {
	out := []string{}
	for _, r := range rs {
		out = append(out, r.Connect+"/"+r.Connector+":"+r.Code)
	}
	return out
}

var topo = RiskFacts{TopologyRead: true, Topics: map[string]TopicFact{
	"orders": {Partitions: 3}, "events": {Partitions: 3, SubjectType: "AVRO"}, "dlq.ok": {Partitions: 1, RetentionRead: true, RetentionMs: 7 * 24 * 3600 * 1000},
	"dlq.short": {Partitions: 1, RetentionRead: true, RetentionMs: 3600 * 1000}, "dlq.unread": {Partitions: 1}, "dlq.forever": {Partitions: 1, RetentionRead: true, RetentionMs: -1},
}}

func TestRiskSilentLoss(t *testing.T) {
	got := codesOf(Risks([]Entry{
		sink("m", "a", map[string]string{"errors.tolerance": "all"}),
		sink("m", "b", map[string]string{"errors.tolerance": "all", "errors.log.enable": "true"}),
		sink("m", "c", map[string]string{"errors.tolerance": "all", "errors.deadletterqueue.topic.name": "dlq.ok"}),
		sink("m", "d", map[string]string{"errors.tolerance": "none"}),
		sink("m", "e", nil),
		{Connect: "m", Connector: Connector{Name: "src", Type: Source, Config: map[string]string{"errors.tolerance": "all"}}},
	}, topo))
	if !slices.Equal(got, []string{"m/a:silent_loss", "m/src:silent_loss"}) {
		t.Errorf("%v", got)
	}
}

func TestRiskTasksOverPartitions(t *testing.T) {
	list := func(cfg map[string]string) []Risk { return Risks([]Entry{sink("m", "a", cfg)}, topo) }
	if r := list(map[string]string{"topics": "orders, events", "tasks.max": "7"}); len(r) != 1 || r[0].Code != RiskTasksOverPartitions || r[0].Values["partitions"] != 6 {
		t.Errorf("over: %+v", r)
	}
	for name, cfg := range map[string]map[string]string{
		"equal":        {"topics": "orders", "tasks.max": "3"},
		"regex":        {"topics.regex": "ord.*", "topics": "orders", "tasks.max": "9"},
		"unknown":      {"topics": "orders,nowhere", "tasks.max": "9"},
		"no tasks.max": {"topics": "orders"},
	} {
		if r := list(cfg); len(r) != 0 {
			t.Errorf("%s: %+v", name, r)
		}
	}
	if r := Risks([]Entry{sink("m", "a", map[string]string{"topics": "orders", "tasks.max": "9"})}, RiskFacts{}); len(r) != 0 {
		t.Errorf("topology not read: %+v", r)
	}
}

func TestRiskDLQ(t *testing.T) {
	q := func(topic string, facts RiskFacts) []string {
		return codesOf(Risks([]Entry{sink("m", "a", map[string]string{"errors.deadletterqueue.topic.name": topic})}, facts))
	}
	if got := q("dlq.gone", topo); !slices.Equal(got, []string{"m/a:dlq_absent"}) {
		t.Errorf("absent: %v", got)
	}
	if got := q("dlq.short", topo); !slices.Equal(got, []string{"m/a:dlq_short"}) {
		t.Errorf("short: %v", got)
	}
	for _, ok := range []string{"dlq.ok", "dlq.unread", "dlq.forever"} {
		if got := q(ok, topo); len(got) != 0 {
			t.Errorf("%s: %v", ok, got)
		}
	}
	if got := q("dlq.gone", RiskFacts{}); len(got) != 0 {
		t.Errorf("topology not read: %v", got)
	}
}

func TestRiskDLQReplication(t *testing.T) {
	facts := func(rf, brokers int, read bool) RiskFacts {
		return RiskFacts{TopologyRead: read, Brokers: brokers, Topics: map[string]TopicFact{"dlq": {Partitions: 1, Replication: rf}}}
	}
	q := func(f RiskFacts) []string {
		return codesOf(Risks([]Entry{sink("m", "a", map[string]string{"errors.deadletterqueue.topic.name": "dlq"})}, f))
	}
	if got := q(facts(1, 5, true)); !slices.Equal(got, []string{"m/a:dlq_replication"}) {
		t.Errorf("1 of 3: %v", got)
	}
	if r := Risks([]Entry{sink("m", "a", map[string]string{"errors.deadletterqueue.topic.name": "dlq"})}, facts(2, 5, true)); len(r) != 1 || r[0].Values["want"] != 3 || r[0].Values["replication"] != 2 {
		t.Errorf("values: %+v", r)
	}
	for name, f := range map[string]RiskFacts{
		"enough":            facts(3, 5, true),
		"fewer brokers":     facts(2, 2, true),
		"one broker":        facts(1, 1, true),
		"replicas unknown":  facts(0, 5, true),
		"topology not read": facts(1, 5, false),
	} {
		if got := q(f); len(got) != 0 {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestRiskSharedGroup(t *testing.T) {
	got := Risks([]Entry{
		sink("m", "a", map[string]string{"consumer.override.group.id": "g"}),
		sink("n", "b", map[string]string{"consumer.override.group.id": "g"}),
		sink("m", "c", nil),
		sink("n", "c", nil),
		sink("m", "d", nil),
	}, topo)
	if !slices.Equal(codesOf(got), []string{"m/a:shared_group", "m/c:shared_group", "n/b:shared_group", "n/c:shared_group"}) {
		t.Fatalf("%v", codesOf(got))
	}
	if w := got[0].Values["with"].([]string); !slices.Equal(w, []string{"n/b"}) {
		t.Errorf("with: %v", w)
	}
}

func TestRiskConverterMismatch(t *testing.T) {
	avro := "io.confluent.connect.avro.AvroConverter"
	run := func(conv, topic string) []string {
		return codesOf(Risks([]Entry{sink("m", "a", map[string]string{"value.converter": conv, "topics": topic})}, topo))
	}
	if got := run("io.confluent.connect.protobuf.ProtobufConverter", "events"); !slices.Equal(got, []string{"m/a:converter_mismatch"}) {
		t.Errorf("mismatch: %v", got)
	}
	for name, got := range map[string][]string{
		"same type":         run(avro, "events"),
		"no subject":        run(avro, "orders"),
		"converter default": run("", "events"),
		"other converter":   run("org.apache.kafka.connect.json.JsonConverter", "events"),
	} {
		if len(got) != 0 {
			t.Errorf("%s: %v", name, got)
		}
	}
}
