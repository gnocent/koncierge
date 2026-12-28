package diag

import (
	"testing"

	"koncierge/internal/source"
)

// Two replicas of one partition late on the same machine are two replicas for the items and one partition for the counters.
func TestLateReplicasCountTheirPartitionsOnce(t *testing.T) {
	topo := &source.Topology{
		Brokers: []source.Broker{{ID: 1, Host: "h1"}, {ID: 2, Host: "h2"}, {ID: 3, Host: "h2"}},
		Topics: []source.Topic{{Name: "orders", MinISR: 1, Partitions: []source.Partition{
			{ID: 0, Leader: 1, Replicas: []int32{1, 2, 3}, ISR: []int32{1}},
		}}},
	}
	for _, is := range Issues(Input{Topology: topo}) {
		if is.Kind != KindOutOfISR {
			continue
		}
		if is.Counts.Partitions != 1 || is.Counts.UnderReplicated != 1 || is.Items[0].Value != 2 {
			t.Errorf("%+v: want 1 partition, 2 replicas in the item", is)
		}
		return
	}
	t.Fatal("no replicas_out_of_isr problem")
}
