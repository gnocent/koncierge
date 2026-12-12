package diag

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/source"
)

// elrTopology has three live brokers and a topic (RF 3, min ISR 2) whose partitions are in the
// states of the ELR: one is given by the caller.
func elrTopology(parts ...source.Partition) *source.Topology {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1, Rack: "a"}, {ID: 2, Rack: "b"}, {ID: 3, Rack: "c"}}}
	topo.Topics = []source.Topic{{Name: "t", MinISR: 2, Partitions: parts}}
	topo.Sort()
	return topo
}

func brk(v ...int32) []int32 { return v }

func TestELROfflineWithoutALostBroker(t *testing.T) {
	topo := elrTopology(
		source.Partition{ID: 0, Leader: -1, Replicas: brk(1, 2, 3), ELR: brk(2, 3), LastKnownELR: brk(2)},
		source.Partition{ID: 1, Leader: -1, Replicas: brk(1, 2, 3), ELR: brk(3)},
		source.Partition{ID: 2, Leader: -1, Replicas: brk(1, 2, 3), ELR: []int32{}, LastKnownELR: brk(1)},
		source.Partition{ID: 3, Leader: -1, Replicas: brk(1, 2, 3), ELR: []int32{}, LastKnownELR: []int32{}},
	)
	issues := Issues(Input{Topology: topo})
	iss := byKind(issues, KindOffline)
	if iss == nil || iss.Counts.Offline != 4 {
		t.Fatalf("offline: %+v", iss)
	}
	want := &ELRInfo{Resumable: 2, Brokers: brk(2, 3), Emptied: 1}
	if iss.ELR == nil || iss.ELR.Resumable != want.Resumable || iss.ELR.Emptied != want.Emptied || !slices.Equal(iss.ELR.Brokers, want.Brokers) {
		t.Errorf("elr: %+v, want %+v", iss.ELR, want)
	}
	if byKind(issues, KindUnderMinISR) != nil || byKind(issues, KindBrokerLost) != nil {
		t.Errorf("only the offline line: %+v", issues)
	}
}

func TestELRUnderMinISR(t *testing.T) {
	topo := elrTopology(
		source.Partition{ID: 0, Leader: 1, Replicas: brk(1, 2, 3), ISR: brk(1), ELR: brk(2)},
		source.Partition{ID: 1, Leader: 1, Replicas: brk(1, 2, 3), ISR: brk(1, 2, 3), ELR: nil}, // healthy: not asked
	)
	iss := byKind(Issues(Input{Topology: topo}), KindUnderMinISR)
	if iss == nil || iss.Counts.UnderMinISR != 1 {
		t.Fatalf("under min ISR: %+v", iss)
	}
	if iss.ELR == nil || iss.ELR.Resumable != 1 || !slices.Equal(iss.ELR.Brokers, brk(2)) || iss.ELR.Emptied != 0 {
		t.Errorf("elr: %+v", iss.ELR)
	}
}

// A stopped broker is a cause: broker_lost takes its partitions, the line is on it.
func TestELROfAStoppedBrokerIsOnBrokerLost(t *testing.T) {
	topo := elrTopology(
		source.Partition{ID: 0, Leader: -1, Replicas: brk(1, 2, 3), ELR: brk(2, 3), LastKnownELR: brk(2)},
		source.Partition{ID: 1, Leader: 1, Replicas: brk(1, 2, 3), ISR: brk(1), ELR: brk(2)},
		source.Partition{ID: 2, Leader: -1, Replicas: brk(1, 2, 3), ELR: []int32{}, LastKnownELR: brk(1)},
	)
	kn := map[int32]source.Broker{1: {ID: 1}, 2: {ID: 2}, 3: {ID: 3}, 4: {ID: 4}}
	for i := range topo.Topics[0].Partitions {
		p := &topo.Topics[0].Partitions[i]
		p.Replicas = append(p.Replicas, 4) // a replica on the broker that stopped
	}
	issues := Issues(Input{Topology: topo, Known: kn})
	iss := byKind(issues, KindBrokerLost)
	if iss == nil || iss.Subject != "4" || iss.Counts.Offline != 2 || iss.Counts.UnderMinISR != 1 {
		t.Fatalf("broker lost: %+v", issues)
	}
	if iss.ELR == nil || iss.ELR.Resumable != 2 || !slices.Equal(iss.ELR.Brokers, brk(2, 3)) || iss.ELR.Emptied != 1 {
		t.Errorf("elr: %+v", iss.ELR)
	}
	if byKind(issues, KindOffline) != nil || byKind(issues, KindUnderMinISR) != nil {
		t.Errorf("absorbed by broker_lost: %+v", issues)
	}
}

// Without the ELR read (Kafka 3.9, a healthy cluster, a past date) nothing is added, not even in
// the JSON of the issue.
func TestELRNotRead(t *testing.T) {
	topo := elrTopology(
		source.Partition{ID: 0, Leader: -1, Replicas: brk(1, 2, 3)},
		source.Partition{ID: 1, Leader: 1, Replicas: brk(1, 2, 3), ISR: brk(1)},
	)
	issues := Issues(Input{Topology: topo})
	if byKind(issues, KindOffline) == nil || byKind(issues, KindUnderMinISR) == nil {
		t.Fatalf("issues: %+v", issues)
	}
	for _, iss := range issues {
		if iss.ELR != nil {
			t.Errorf("%s: elr %+v", iss.Kind, iss.ELR)
		}
		raw, _ := json.Marshal(iss)
		if strings.Contains(string(raw), "elr") {
			t.Errorf("%s: %s", iss.Kind, raw)
		}
	}
	// Read, with no partition that can resume: the zero is told.
	topo.Topics[0].Partitions[0].ELR = []int32{}
	iss := byKind(Issues(Input{Topology: topo}), KindOffline)
	raw, _ := json.Marshal(iss.ELR)
	if iss.ELR == nil || string(raw) != `{"resumable":0,"brokers":[]}` {
		t.Errorf("read and empty: %s", raw)
	}
}

// A partition under its min ISR that has a leader has lost nothing: with no ELR it has nothing to wait for,
// and the line of the issue must not say that none can resume without loss. Offline ones still do.
func TestAnUnderMinISRPartitionWithALeaderAndNoELRSaysNothingOfIt(t *testing.T) {
	topo := elrTopology(
		source.Partition{ID: 0, Leader: 1, Replicas: brk(1, 2, 3), ISR: brk(1), ELR: []int32{}, LastKnownELR: brk(2)},
	)
	if iss := byKind(Issues(Input{Topology: topo}), KindUnderMinISR); iss == nil || iss.ELR != nil {
		t.Errorf("a partition with a leader and no ELR: %+v", iss)
	}
	// With an offline one next to it (on one broker that is lost), the zero and the empty ELR are for it only.
	topo = elrTopology(
		source.Partition{ID: 0, Leader: 1, Replicas: brk(1, 2, 3, 4), ISR: brk(1), ELR: []int32{}, LastKnownELR: brk(2)},
		source.Partition{ID: 1, Leader: -1, Replicas: brk(1, 2, 3, 4), ELR: []int32{}, LastKnownELR: []int32{}},
	)
	kn := map[int32]source.Broker{1: {ID: 1}, 2: {ID: 2}, 3: {ID: 3}, 4: {ID: 4}}
	iss := byKind(Issues(Input{Topology: topo, Known: kn}), KindBrokerLost)
	if iss == nil || iss.ELR == nil || iss.ELR.Resumable != 0 || iss.ELR.Emptied != 0 {
		t.Fatalf("broker lost: %+v", iss)
	}
	raw, _ := json.Marshal(iss.ELR)
	if string(raw) != `{"resumable":0,"brokers":[]}` {
		t.Errorf("elr: %s", raw)
	}
}
