package clusters

import (
	"strings"
	"sync/atomic"

	"koncierge/internal/config"
	"koncierge/internal/source"
)

// The nature of a topic, from its name and its drapeau alone, by the patterns Kafka documents:
//   - kafka: the internal topics of Kafka (__consumer_offsets, __transaction_state, __share_group_state), the flag IsInternal;
//   - streams: the suffixes -changelog and -repartition of Kafka Streams;
//   - connect: connect-configs, connect-offsets and connect-status (the names of the example configuration of Kafka
//     Connect), and the internal topics of MirrorMaker 2 (a name that starts with mm2 and ends with .internal, or ends with
//     .checkpoints.internal). No other name is guessed: a suffix .internal alone is not a pattern (metrics.internal is
//     an application topic), and an installation that names its Connect topics otherwise stays "user";
//   - other: a name that starts with _ (_schemas, _confluent-…);
//   - user: every other topic.
const (
	NatureUser    = "user"
	NatureKafka   = "kafka"
	NatureStreams = "streams"
	NatureConnect = "connect"
	NatureOther   = "other"
	NatureAll     = "all" // a filter value, never the nature of a topic
)

// topicNatures are the values of the parameter nature of the list of topics.
var topicNatures = []string{NatureUser, NatureKafka, NatureStreams, NatureConnect, NatureOther, NatureAll}

// topicNatureOf gives the nature of a topic.
func topicNatureOf(tp *source.Topic) string {
	n := tp.Name
	switch {
	case tp.Internal:
		return NatureKafka
	case strings.HasSuffix(n, "-changelog") || strings.HasSuffix(n, "-repartition"):
		return NatureStreams
	case n == "connect-configs" || n == "connect-offsets" || n == "connect-status",
		strings.HasPrefix(n, "mm2") && strings.HasSuffix(n, ".internal"),
		strings.HasSuffix(n, ".checkpoints.internal"):
		return NatureConnect
	case strings.HasPrefix(n, "_"):
		return NatureOther
	}
	return NatureUser
}

// declaredRuns counts the sets of declared topics computed: a test asserts one per request, never one per topic.
var declaredRuns atomic.Int64

// declaredTopics is the set of the topics that the administrator declared as internal to a Connect cluster (nil when none).
// It comes from the configuration, computed once per request.
func (c *Cluster) declaredTopics() declaredTopics {
	declaredRuns.Add(1)
	cfgs := make([]config.Connect, len(c.connects))
	for i, cc := range c.connects {
		cfgs[i] = cc.cfg
	}
	return declaredTopicsOf(cfgs)
}

// natureOf gives the nature of a topic: "connect" for a topic that a Connect cluster declares, topicNatureOf otherwise. A triplet
// recognised by its name changes nothing here.
func (d declaredTopics) natureOf(tp *source.Topic) string {
	if _, ok := d[tp.Name]; ok {
		return NatureConnect
	}
	return topicNatureOf(tp)
}

// declaredBy gives the Connect cluster that declares the topic as internal, "" when none does.
func (d declaredTopics) declaredBy(name string) string { return d[name] }
