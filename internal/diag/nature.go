package diag

import (
	"strings"

	"koncierge/internal/source"
	"koncierge/internal/streams"
)

// The nature of a topic, from its name and its flag alone, by the patterns Kafka documents:
//   - kafka: the internal topics of Kafka (__consumer_offsets, __transaction_state, __share_group_state), the flag Internal;
//   - streams: the suffixes -changelog and -repartition of Kafka Streams, and the topics of its joins by foreign key
//     (streams.IsRepartition);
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
)

// NatureOf gives the nature of a topic.
func NatureOf(tp *source.Topic) string {
	n := tp.Name
	switch {
	case tp.Internal:
		return NatureKafka
	case strings.HasSuffix(n, "-changelog") || streams.IsRepartition(n):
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

// Technical says that a topic is not one of the users: Kafka, Kafka Streams, Connect (the topics that a Connect cluster
// declares as internal, by name, included) or the registry. Every count of topics that says "technical" counts by this.
func Technical(tp *source.Topic, declared map[string]string) bool {
	if _, ok := declared[tp.Name]; ok {
		return true
	}
	return NatureOf(tp) != NatureUser
}

// TechnicalIn counts the technical topics of a list.
func TechnicalIn(topics []source.Topic, declared map[string]string) int {
	n := 0
	for i := range topics {
		if Technical(&topics[i], declared) {
			n++
		}
	}
	return n
}
