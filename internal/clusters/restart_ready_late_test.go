package clusters

import (
	"testing"

	"koncierge/internal/source"
)

// A copy as large as its leader that is still out of the ISR has no known end, and an end is never past.
func TestLateBrokersSayNoPastEnd(t *testing.T) {
	r := rigWith(t, openCluster)
	now := r.clk.Now().UnixMilli()
	topo := &source.Topology{At: now, LogDirsAt: now - 60_000,
		Topics:       []source.Topic{{Name: "t", Partitions: []source.Partition{{Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1}}}}},
		ReplicaSizes: []source.ReplicaSize{{Topic: "t", Broker: 1, Size: 100}, {Topic: "t", Broker: 2, Size: 100}}}
	out, err := r.c.lateBrokers(r.ctx, topo, map[int32][]string{2: {source.PartitionKey("t", 0)}})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].MissingBytes == nil || out[0].EndMs != 0 {
		t.Errorf("%+v", out)
	}
}
