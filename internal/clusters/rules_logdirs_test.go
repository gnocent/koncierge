package clusters

import (
	"testing"

	"koncierge/internal/source"
)

// A failed log directory lists none of its replicas: a topic that has one there with no size known is not sized (its
// size would be short of that replica), the others are, and a directory that could not be read still sizes nothing.
func TestTopicBytesWithALogDirOffline(t *testing.T) {
	topo := &source.Topology{
		LogDirs:      []source.LogDir{{Broker: 1, Dir: "/a", Total: 10, Usable: 5}, {Broker: 1, Dir: "/b", Total: -1, Usable: -1, Offline: true}},
		Topics:       []source.Topic{{Name: "orders"}, {Name: "events"}},
		ReplicaSizes: []source.ReplicaSize{{Topic: "orders", Broker: 1, Size: 100}, {Topic: "orders", Partition: 1, Broker: 1, Size: 50}, {Topic: "events", Broker: 1, Size: 7}},
		SizeGaps:     []string{"orders"},
	}
	if got := topicBytes(topo); len(got) != 1 || got["events"] != 7 {
		t.Errorf("sizes: %v", got)
	}
	topo.SizeGaps = nil
	if got := topicBytes(topo); got["orders"] != 150 || got["events"] != 7 {
		t.Errorf("sizes once the gap is filled: %v", got)
	}
	topo.LogDirs[0].Err = "no answer"
	if got := topicBytes(topo); got != nil {
		t.Errorf("sizes with a directory not read: %v", got)
	}
}
