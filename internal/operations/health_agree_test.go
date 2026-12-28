package operations

import (
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// The same topology gives the same counts to Counts, to the summary of an operation and to the impact of a broker, and the
// minimum in sync replicas is bounded to the copies of a partition from Kafka 3.7 only.
func TestPartitionHealthIsOneCount(t *testing.T) {
	build := func(level int16) *source.Topology {
		return &source.Topology{
			Brokers:  []source.Broker{{ID: 1}, {ID: 2}, {ID: 3}},
			Features: &kafkaclient.Features{Levels: map[string]int16{kafkaclient.MetadataVersionFeature: level}},
			Topics: []source.Topic{
				{Name: "lone", MinISR: 2, Partitions: []source.Partition{{ID: 0, Leader: 1, Replicas: []int32{1}, ISR: []int32{1}}}},
				{Name: "gone", MinISR: 1, Partitions: []source.Partition{{ID: 0, Leader: -1, Replicas: []int32{1, 2}, ISR: []int32{}}}},
				{Name: "wide", MinISR: 3, Partitions: []source.Partition{{ID: 0, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1, 2}}}},
			},
		}
	}
	for _, c := range []struct {
		name     string
		level    int16
		underMin int
	}{{"3.6", kafkaclient.MetadataVersion37 - 1, 2}, {"3.9", 21, 0}} {
		topo := build(c.level)
		counts := topo.Counts()
		snap := TakeSnapshot(diag.Input{Topology: topo}, nil).Cluster
		imp := diag.RealImpact(topo, nil, 1)
		if counts.Offline != 1 || snap.Offline != 1 || imp.Offline != 1 {
			t.Errorf("%s offline: Counts %d, snapshot %d, impact %d, want 1", c.name, counts.Offline, snap.Offline, imp.Offline)
		}
		if counts.UnderMinISR != c.underMin || snap.UnderMinISR != c.underMin || imp.UnderMinISR != c.underMin {
			t.Errorf("%s under min: Counts %d, snapshot %d, impact %d, want %d", c.name, counts.UnderMinISR, snap.UnderMinISR, imp.UnderMinISR, c.underMin)
		}
		if counts.UnderReplicated != 0 || snap.UnderReplicated != 0 || imp.UnderReplicated != 0 {
			t.Errorf("%s under-replicated: Counts %d, snapshot %d, impact %d, an offline partition is not also one, want 0", c.name, counts.UnderReplicated, snap.UnderReplicated, imp.UnderReplicated)
		}
	}
	nofeat := build(21)
	nofeat.Features = nil
	if got := nofeat.Counts().UnderMinISR; got != 2 {
		t.Errorf("no version read: %d under min, want 2 (the strict rule)", got)
	}
}

// A topic of 2 copies with a minimum of 3 is closed to acks=all in Kafka 3.6 (the stop adds nothing), and open in 3.9 until a
// broker stops (the stop closes it).
func TestStopOfABrokerOnATopicWiderThanItsCopies(t *testing.T) {
	for _, c := range []struct {
		name  string
		level int16
		added int
	}{{"3.6", 14, 0}, {"3.9", 21, 2}} {
		topo := &source.Topology{
			Brokers:  []source.Broker{{ID: 1}, {ID: 2}, {ID: 3}},
			Features: &kafkaclient.Features{Levels: map[string]int16{kafkaclient.MetadataVersionFeature: c.level}},
			Topics:   []source.Topic{{Name: "wide", MinISR: 3, Partitions: []source.Partition{{ID: 0, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1, 2}}, {ID: 1, Leader: 2, Replicas: []int32{1, 2}, ISR: []int32{1, 2}}}}},
		}
		ex, ok := diag.Expose(diag.Input{Topology: topo}, diag.ScopeBroker, "1")
		if !ok || ex.UnderMinISRAdded != c.added {
			t.Errorf("%s: the stop adds %d partitions under their minimum (read %v), want %d", c.name, ex.UnderMinISRAdded, ok, c.added)
		}
	}
}
