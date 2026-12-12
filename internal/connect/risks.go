package connect

import (
	"slices"
	"strconv"
	"strings"
)

// Configurations that lose data or do nothing without saying so (CON-20). A pure function on the masked configuration of the
// connectors, the topology and the subjects known: each risk is a phrase for the screen, not a problem and not a score. What is not
// read (a topic absent from the facts, a retention not read, a setting a connector does not give) is never a risk.

// Risk codes.
const (
	RiskSilentLoss          = "silent_loss"
	RiskTasksOverPartitions = "tasks_over_partitions"
	RiskDLQAbsent           = "dlq_absent"
	RiskDLQShort            = "dlq_short"
	RiskDLQReplication      = "dlq_replication"
	RiskSharedGroup         = "shared_group"
	RiskConverterMismatch   = "converter_mismatch"
)

// DLQMinRetentionMs is the retention under which a queue of dead letters is short: a day.
const DLQMinRetentionMs = 24 * 3600 * 1000

// Entry is a connector with the Connect cluster it runs in.
type Entry struct {
	Connect string
	Connector
}

// TopicFact is what is known of a topic: its partitions, its retention when read, and the type of the subject registered for it
// ("AVRO", "PROTOBUF" or "JSON", empty when none is known).
type TopicFact struct {
	Partitions    int
	RetentionMs   int64
	RetentionRead bool
	SubjectType   string
	// Replication is the fewest replicas of its partitions; 0 when it has none to count.
	Replication int
}

// RiskFacts are the facts around the connectors. Topics is meaningful only when TopologyRead: a topic absent from a topology that
// was read does not exist; without the topology nothing is known of any topic.
type RiskFacts struct {
	TopologyRead bool
	Topics       map[string]TopicFact
	// Brokers is how many brokers the topology lists.
	Brokers int
}

// Risk is a risk of a connector. Values hold the figures and names the phrase quotes.
type Risk struct {
	Connect   string         `json:"connect"`
	Connector string         `json:"connector"`
	Code      string         `json:"code"`
	Values    map[string]any `json:"values,omitempty"`
}

// ConsumerGroup is the group a sink reads with: its own override, else connect-<name>.
func ConsumerGroup(c Connector) string {
	if g := c.Config["consumer.override.group.id"]; g != "" {
		return g
	}
	return "connect-" + c.Name
}

// Risks lists the risks of the connectors, sorted by connect, connector and code.
func Risks(list []Entry, facts RiskFacts) []Risk {
	var out []Risk
	add := func(e Entry, code string, values map[string]any) {
		out = append(out, Risk{Connect: e.Connect, Connector: e.Name, Code: code, Values: values})
	}
	groups := map[string][]Entry{}
	for _, e := range list {
		if e.Type == Sink {
			g := ConsumerGroup(e.Connector)
			groups[g] = append(groups[g], e)
		}
	}
	for _, e := range list {
		cfg := e.Config
		dlq := cfg["errors.deadletterqueue.topic.name"]
		if cfg["errors.tolerance"] == "all" && dlq == "" && cfg["errors.log.enable"] != "true" {
			add(e, RiskSilentLoss, nil)
		}
		if e.Type != Sink {
			continue
		}
		if dlq != "" && facts.TopologyRead {
			if f, ok := facts.Topics[dlq]; !ok {
				add(e, RiskDLQAbsent, map[string]any{"topic": dlq})
			} else if f.RetentionRead && f.RetentionMs >= 0 && f.RetentionMs < DLQMinRetentionMs {
				add(e, RiskDLQShort, map[string]any{"topic": dlq, "retention_ms": f.RetentionMs})
			}
			// The rule of the internal topics: 3 replicas, or the number of brokers when fewer.
			if f, ok := facts.Topics[dlq]; ok && f.Replication > 0 && facts.Brokers > 0 && f.Replication < min(3, facts.Brokers) {
				add(e, RiskDLQReplication, map[string]any{"topic": dlq, "replication": f.Replication, "want": min(3, facts.Brokers)})
			}
		}
		topics := sinkTopics(cfg)
		if max, err := strconv.Atoi(cfg["tasks.max"]); err == nil && len(topics) > 0 && facts.TopologyRead {
			total, all := 0, true
			for _, t := range topics {
				f, ok := facts.Topics[t]
				all = all && ok && f.Partitions > 0
				total += f.Partitions
			}
			if all && max > total {
				add(e, RiskTasksOverPartitions, map[string]any{"tasks_max": max, "partitions": total})
			}
		}
		if g := groups[ConsumerGroup(e.Connector)]; len(g) > 1 {
			with := []string{}
			for _, o := range g {
				if o.Connect != e.Connect || o.Name != e.Name {
					with = append(with, o.Connect+"/"+o.Name)
				}
			}
			slices.Sort(with)
			add(e, RiskSharedGroup, map[string]any{"group": ConsumerGroup(e.Connector), "with": with})
		}
		if want := converterType(cfg["value.converter"]); want != "" {
			for _, t := range topics {
				if got := facts.Topics[t].SubjectType; got != "" && got != want {
					add(e, RiskConverterMismatch, map[string]any{"converter": want, "topic": t, "subject": got})
					break
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b Risk) int {
		return strings.Compare(a.Connect+"\x00"+a.Connector+"\x00"+a.Code, b.Connect+"\x00"+b.Connector+"\x00"+b.Code)
	})
	return out
}

// sinkTopics are the topics a sink names; none when it reads by pattern (topics.regex), whose topics are not known from the settings.
func sinkTopics(cfg map[string]string) []string {
	if cfg["topics.regex"] != "" {
		return nil
	}
	var out []string
	for _, t := range strings.Split(cfg["topics"], ",") {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// converterType gives the subject type a schema converter expects, "" for any other converter or none (the default of the worker).
func converterType(class string) string {
	switch {
	case strings.Contains(class, "AvroConverter"):
		return "AVRO"
	case strings.Contains(class, "ProtobufConverter"):
		return "PROTOBUF"
	case strings.Contains(class, "JsonSchemaConverter"):
		return "JSON"
	}
	return ""
}
