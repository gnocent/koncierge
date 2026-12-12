package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/source"
)

// A group whose partition of __consumer_offsets has no leader is unread: its offsets would pass for none. The others are not.
func TestUnreadGroupsByPartitionLeader(t *testing.T) {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1}}}
	const n = 4
	tp := source.Topic{Name: source.OffsetsTopic}
	for p := range n {
		tp.Partitions = append(tp.Partitions, source.Partition{ID: int32(p), Leader: 1})
	}
	lost := source.OffsetsPartition("billing", n)
	tp.Partitions[lost].Leader = -1
	topo.Topics = []source.Topic{tp}
	other := "analytics"
	for source.OffsetsPartition(other, n) == lost {
		other += "x"
	}
	got := unreadGroups(topo, []string{"billing", other})
	if !slices.Equal(got, []string{"billing"}) {
		t.Errorf("unread: %v", got)
	}
	topo.GroupsIncomplete = true
	if got := unreadGroups(topo, []string{"billing", other}); len(got) != 2 {
		t.Errorf("incomplete: %v", got)
	}
}
