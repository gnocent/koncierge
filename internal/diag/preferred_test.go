package diag

import (
	"testing"

	"koncierge/internal/source"
)

func preferredInput(parts ...source.Partition) Input {
	topo := &source.Topology{
		Brokers: []source.Broker{{ID: 1}, {ID: 2}, {ID: 3}},
		Topics:  []source.Topic{{Name: "orders", Partitions: parts}},
	}
	return Input{Topology: topo}
}

// Only the partitions led by another broker than the preferred one, while the preferred is alive and in the ISR and
// nothing moves, count; the objects are the brokers that lack the lead.
func TestPreferredIssueCountsWhatCouldBeElectedBack(t *testing.T) {
	in := preferredInput(
		source.Partition{ID: 0, Leader: 1, Replicas: []int32{1, 2, 3}, ISR: []int32{1, 2, 3}},                     // at home
		source.Partition{ID: 1, Leader: 2, Replicas: []int32{1, 2, 3}, ISR: []int32{1, 2, 3}},                     // counts: broker 1
		source.Partition{ID: 2, Leader: 3, Replicas: []int32{1, 2, 3}, ISR: []int32{1, 2, 3}},                     // counts: broker 1
		source.Partition{ID: 3, Leader: 1, Replicas: []int32{2, 1, 3}, ISR: []int32{1, 2, 3}},                     // counts: broker 2
		source.Partition{ID: 4, Leader: 2, Replicas: []int32{1, 2, 3}, ISR: []int32{2, 3}},                        // the preferred is out of the ISR
		source.Partition{ID: 5, Leader: 2, Replicas: []int32{9, 2, 3}, ISR: []int32{9, 2, 3}},                     // the preferred is not a broker of the cluster
		source.Partition{ID: 6, Leader: 2, Replicas: []int32{1, 2, 3}, ISR: []int32{1, 2, 3}, Adding: []int32{3}}, // moving
		source.Partition{ID: 7, Leader: -1, Replicas: []int32{1, 2, 3}, ISR: []int32{}},                           // no leader: another problem
		source.Partition{ID: 8, Leader: 2, Replicas: []int32{1}, ISR: []int32{1}},                                 // one replica
	)
	is, ok := PreferredIssue(in)
	if !ok || is.Kind != KindLeadersNotPreferred || is.Severity != Info || is.Counts.Partitions != 3 || is.Total != 2 || len(is.Items) != 2 {
		t.Fatalf("%+v %v", is, ok)
	}
	if is.Items[0].Name != "1" || is.Items[0].Value != 2 || is.Items[1].Name != "2" || is.Items[1].Value != 1 {
		t.Errorf("items: %+v", is.Items)
	}
	if len(is.Focus.Brokers) != 2 || is.Focus.Brokers[0] != 1 || is.Focus.Brokers[1] != 2 {
		t.Errorf("focus: %+v", is.Focus)
	}
}

func TestPreferredIssueNothingToSay(t *testing.T) {
	in := preferredInput(source.Partition{ID: 0, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1, 2}})
	if _, ok := PreferredIssue(in); ok {
		t.Error("leaders at home")
	}
	if _, ok := PreferredIssue(Input{}); ok {
		t.Error("no topology")
	}
}

// A partition that a restart moved a minute ago is not named by the problem: only the brokers and the items of the
// partitions kept by the caller are.
func TestPreferredIssueOfNamesOnlyTheKeptPartitions(t *testing.T) {
	in := preferredInput(
		source.Partition{ID: 1, Leader: 2, Replicas: []int32{1, 2, 3}, ISR: []int32{1, 2, 3}}, // away for long: broker 1
		source.Partition{ID: 3, Leader: 1, Replicas: []int32{2, 1, 3}, ISR: []int32{1, 2, 3}}, // away for a minute: broker 2
	)
	is, ok := PreferredIssueOf(in, func(key string) bool { return key == source.PartitionKey("orders", 1) })
	if !ok || is.Counts.Partitions != 1 || len(is.Items) != 1 || is.Items[0].Name != "1" || len(is.Focus.Brokers) != 1 || is.Focus.Brokers[0] != 1 {
		t.Fatalf("%+v %v", is, ok)
	}
	if _, ok := PreferredIssueOf(in, func(string) bool { return false }); ok {
		t.Error("nothing kept, still said")
	}
}

// A partition without a replica is read as no problem, not as a panic.
func TestPreferredAwayReadsAPartitionWithoutReplica(t *testing.T) {
	in := preferredInput(source.Partition{ID: 0, Leader: 2}, source.Partition{ID: 1, Leader: 2, Replicas: []int32{1, 2}, ISR: []int32{1, 2}})
	if _, keys, ok := preferredAway(in, nil); !ok || len(keys) != 1 {
		t.Errorf("keys %v, ok %v, want the one partition with replicas", keys, ok)
	}
}
