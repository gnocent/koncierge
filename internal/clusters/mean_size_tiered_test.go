package clusters

import (
	"testing"

	"koncierge/internal/source"
)

// A topic in tiered storage has no mean message size: its offsets count the remote segments, its sizes only the local ones.
func TestTieredTopicHasNoMeanSize(t *testing.T) {
	tp := &source.Topic{Name: "t", Partitions: []source.Partition{{ID: 0, Leader: 1}}}
	sizes := map[source.PartitionRef]int64{{Topic: "t", Partition: 0}: 1000}
	off := &source.OffsetsSample{Start: map[string]map[int32]int64{"t": {0: 0}}, End: map[string]map[int32]int64{"t": {0: 100}}}
	if m, ok := meanSizeOf(tp, sizes, off); !ok || m != 10 {
		t.Fatalf("untiered mean = %d %v, want 10", m, ok)
	}
	tp.RemoteStorage = true
	if _, ok := meanSizeOf(tp, sizes, off); ok {
		t.Error("a tiered topic has a mean size")
	}
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1}}, Topics: []source.Topic{*tp}}
	if got, partial := leaderBytes(topo, off, map[string]float64{source.PartitionKey("t", 0): 5}); got[1] != 0 || !partial[1] {
		t.Errorf("bytes in of a broker that leads a tiered topic = %v partial=%v, want 0 and partial", got[1], partial[1])
	}
}
