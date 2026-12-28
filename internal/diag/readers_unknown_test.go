package diag

import (
	"slices"
	"testing"

	"koncierge/internal/source"
)

// A consumer group that may be missing may read any topic: while a coordinator does not answer, or a partition of
// __consumer_offsets has no leader, no topic is said without a reader.
func TestNoTopicIsWithoutReaderWhileAConsumerGroupMayBeMissing(t *testing.T) {
	topo := func(leader int32, incomplete bool) *source.Topology {
		return &source.Topology{GroupsIncomplete: incomplete, Brokers: []source.Broker{{ID: 1}},
			Topics: []source.Topic{{Name: source.OffsetsTopic, Internal: true, Partitions: []source.Partition{{Leader: leader}}}, {Name: "unread"}}}
	}
	for _, c := range []struct {
		name    string
		topo    *source.Topology
		unknown bool
	}{
		{"all answer", topo(1, false), false},
		{"a coordinator does not answer", topo(1, true), true},
		{"a partition of the positions without a leader", topo(-1, false), true},
		{"its leader is a broker that is gone", topo(9, false), true},
		{"back to normal", topo(1, false), false},
	} {
		in := Input{Topology: c.topo, Lags: []GroupLag{}}
		if got := ReadersUnknown(in); got != c.unknown {
			t.Errorf("%s: unknown %v", c.name, got)
		}
		said := slices.ContainsFunc(Issues(in), func(i Issue) bool { return i.Kind == KindNoReader })
		if said == c.unknown || NoReaderTopics(in)["unread"] == c.unknown {
			t.Errorf("%s: problem %v, topics %v", c.name, said, NoReaderTopics(in))
		}
	}
}
