package diag

import (
	"slices"
	"testing"

	"koncierge/internal/source"
)

func TestBrokerReplicas(t *testing.T) {
	part := func(id, leader int32, replicas, isr []int32) source.Partition {
		return source.Partition{ID: id, Leader: leader, Replicas: replicas, ISR: isr}
	}
	topo := &source.Topology{
		Brokers: []source.Broker{{ID: 1, Rack: "a"}, {ID: 2, Rack: "b"}, {ID: 3, Rack: "c"}, {ID: 4, Rack: "c"}},
		Topics: []source.Topic{{Name: "orders", MinISR: 2, Partitions: []source.Partition{
			part(0, 1, []int32{1, 2, 3}, []int32{1, 2, 3}), // led, stays open
			part(1, 2, []int32{2, 1, 3}, []int32{2, 3}),    // copy out of the ISR
			part(2, -1, []int32{1, 2}, []int32{1}),         // no leader
			part(3, 1, []int32{1, 2}, []int32{1, 2}),       // led, closes
			part(4, 2, []int32{2, 3}, []int32{2, 3}),       // not held
			part(5, 2, []int32{2, 1}, []int32{2}),          // closed already
		}}},
	}
	got, ok := BrokerReplicas(Input{Topology: topo}, 1, ReplicaSources{
		Size:   func(_ string, p int32) (int64, bool, bool) { return 100, p != 3, false },
		Rate:   func(string, int32) (float64, bool) { return 2, true },
		Family: func(string) string { return "orders" },
	})
	if !ok || len(got.Topics) != 1 || len(got.Topics[0].Replicas) != 5 || got.Topics[0].Family != "orders" || got.Topics[0].MinISR != 2 {
		t.Fatalf("%v %+v", ok, got)
	}
	s := got.Summary
	if s.Replicas != 5 || s.Topics != 1 || s.Leaders != 2 || s.Copies != 3 || s.Late != 2 || s.Stays != 2 || s.Closed != 2 || s.Offline != 1 {
		t.Errorf("sums: %+v", s)
	}
	if s.Bytes == nil || *s.Bytes != 400 || s.BytesUnknown != 1 || s.Rate == nil || *s.Rate != 4 {
		t.Errorf("measures: %+v", s)
	}
	r := got.Topics[0].Replicas
	if r[0].Next == nil || *r[0].Next != 2 || r[0].Left != 2 || r[0].After != "" {
		t.Errorf("led: %+v", r[0])
	}
	if r[1].Role != RoleOutOfISR || *r[1].Leader != 2 || r[1].Next != nil || len(r[1].Others) != 2 {
		t.Errorf("late: %+v", r[1])
	}
	if r[2].Leader != nil || r[2].Next != nil || r[2].After != AfterOffline || r[2].Left != 0 {
		t.Errorf("leaderless: %+v", r[2])
	}
	if r[3].After != AfterClosed || r[3].Size != nil {
		t.Errorf("closing: %+v", r[3])
	}
	// The stop is not blamed for what is already offline or read only.
	if s.OfflineNow != 1 || s.ClosedNow != 1 || r[2].Was != AfterOffline || r[3].Was != "" || r[4].Was != AfterClosed {
		t.Errorf("already so: %+v %+v", s, r)
	}
	// The leaderless partition has no source; broker 4 holds nothing and is told all the same.
	share := func(sends, gets, late int) *ReplicaShare { return &ReplicaShare{sends, gets, late} }
	want := []ReplicaPeer{{ID: 1, Replicas: 5, ReplicaShare: share(0, 0, 0)}, {ID: 2, Replicas: 6, ReplicaShare: share(2, 2, 2)}, {ID: 3, Replicas: 3, ReplicaShare: share(0, 1, 0)}, {ID: 4, ReplicaShare: share(0, 0, 0)}}
	for i, b := range got.Brokers {
		if b.ID != want[i].ID || b.Replicas != want[i].Replicas || *b.ReplicaShare != *want[i].ReplicaShare {
			t.Errorf("broker %d: %+v %+v, want %+v", b.ID, b, b.ReplicaShare, want[i])
		}
	}
	if len(got.Brokers) != 4 {
		t.Errorf("brokers: %+v", got.Brokers)
	}
	// Since the date compared to: partition 1 arrived, 3 leads now, a partition of a topic gone since has left.
	ref := func(topic string, p int32) source.PartitionRef {
		return source.PartitionRef{Topic: topic, Partition: p}
	}
	then, _ := BrokerReplicas(Input{Topology: topo}, 1, ReplicaSources{
		Growth:   func(_ string, p int32) (int64, bool) { return int64(p) - 1, p != 5 },
		Before:   map[source.PartitionRef]bool{ref("orders", 0): true, ref("orders", 2): false, ref("orders", 3): false, ref("orders", 5): false, ref("old", 7): true},
		Size:     func(string, int32) (int64, bool, bool) { return 100, true, false },
		GoneSize: func(topic string, p int32) (int64, bool) { return 30, topic == "old" && p == 7 },
	})
	// Partition 1 arrived with its bytes, 7 of "old" left with its own: neither is a growth.
	if s := then.Summary; s.ArrivedBytes == nil || *s.ArrivedBytes != 100 || s.GoneBytes == nil || *s.GoneBytes != 30 {
		t.Errorf("arrived, gone: %+v", s)
	}
	tr := then.Topics
	if len(tr) != 2 || tr[0].Topic != "old" || !slices.Equal(tr[0].Gone, []int32{7}) || len(tr[0].Replicas) != 0 || then.Summary.Topics != 1 || tr[1].Gone != nil {
		t.Fatalf("gone: %+v", tr)
	}
	if r := tr[1].Replicas; r[0].Change != "" || r[1].Change != ChangeArrived || r[3].Change != ChangeLed || *r[3].Growth != 2 || r[4].Growth != nil {
		t.Errorf("changes: %+v", r)
	}
	if g := then.Summary.Growth; g == nil || *g != 2 || then.Summary.Top[0] != (ReplicaTop{ByGrowth, "orders", 3, 2}) {
		t.Errorf("growth: %+v", then.Summary)
	}
	if _, ok := BrokerReplicas(Input{Topology: topo}, 9, ReplicaSources{}); ok {
		t.Error("broker 9 does not exist")
	}
}

// The partition that weighs on the broker is named, and set apart on its topic.
func TestBrokerReplicasHeavy(t *testing.T) {
	topo := &source.Topology{
		Brokers: []source.Broker{{ID: 1, Rack: "a"}, {ID: 2, Rack: "a"}, {ID: 3, Rack: "a"}, {ID: 4, Rack: "b"}},
		Topics:  []source.Topic{{Name: "orders"}},
		LogDirs: []source.LogDir{{Broker: 2, Total: 100e9, Usable: 50e9}, {Broker: 3, Total: 100e9, Usable: 70e9}, {Broker: 4, Total: 100e9, Usable: 99e9}},
	}
	for i := range int32(4) {
		topo.Topics[0].Partitions = append(topo.Topics[0].Partitions, source.Partition{ID: i, Leader: 1, Replicas: []int32{1}, ISR: []int32{1}})
	}
	src := ReplicaSources{Size: func(_ string, p int32) (int64, bool, bool) {
		if p == 2 {
			return 10e9, true, false
		}
		return 1e9, true, false
	}}
	ask := func(id int32) ReplicaSet {
		got, _ := BrokerReplicas(Input{Topology: topo}, id, src)
		return got
	}
	got := ask(1)
	if h := got.Summary.Heavy; h == nil || h.Partition != 2 || h.Share != 1 || !slices.Equal(got.Topics[0].Replicas[2].Apart, []string{ByDisk}) || got.Topics[0].Replicas[0].Apart != nil {
		t.Fatalf("heavy: %+v %+v", h, got.Topics[0].Replicas)
	}
}

// No replica is named for weighing when the sizes are not all known.
func TestBrokerReplicasNoHeavyUnsized(t *testing.T) {
	topo := &source.Topology{
		Brokers: []source.Broker{{ID: 1, Rack: "a"}},
		Topics:  []source.Topic{{Name: "orders"}},
	}
	for i := range int32(5) {
		topo.Topics[0].Partitions = append(topo.Topics[0].Partitions, source.Partition{ID: i, Leader: 1, Replicas: []int32{1}, ISR: []int32{1}})
	}
	got, _ := BrokerReplicas(Input{Topology: topo}, 1, ReplicaSources{Size: func(_ string, p int32) (int64, bool, bool) {
		if p == 2 {
			return 10e9, true, false
		}
		return 1e9, p != 4, false
	}})
	if got.Summary.Heavy != nil {
		t.Errorf("unsized: %+v", got.Summary.Heavy)
	}
}

// Without the min.insync.replicas of the topic, nothing says that a partition stays writable once the broker is stopped.
func TestBrokerReplicasMinUnread(t *testing.T) {
	part := func(id int32, replicas []int32) source.Partition {
		return source.Partition{ID: id, Leader: replicas[0], Replicas: replicas, ISR: replicas}
	}
	topo := &source.Topology{
		Brokers: []source.Broker{{ID: 1}, {ID: 2}},
		Topics: []source.Topic{
			{Name: "none", Partitions: []source.Partition{part(0, []int32{1, 2}), part(1, []int32{1})}},
			{Name: "refused", MinISR: 1, ConfigUnread: true, Partitions: []source.Partition{part(0, []int32{1, 2})}},
			{Name: "read", MinISR: 1, Partitions: []source.Partition{part(0, []int32{1, 2})}},
		},
	}
	got, _ := BrokerReplicas(Input{Topology: topo}, 1, ReplicaSources{})
	s := got.Summary
	if s.Replicas != 4 || s.Offline != 1 || s.MinUnread != 2 || s.Stays != 1 {
		t.Errorf("sums: %+v", s)
	}
	for _, tp := range got.Topics {
		if want := map[string]int32{"read": 1}[tp.Topic]; tp.MinISR != want {
			t.Errorf("%s: min_isr %d, want %d", tp.Topic, tp.MinISR, want)
		}
	}
}

func TestDisksOf(t *testing.T) {
	const tb = int64(1) << 40
	dir := func(name string, usable int64) source.LogDir {
		return source.LogDir{Broker: 1, Dir: name, Total: tb, Usable: usable}
	}
	topo := &source.Topology{LogDirs: []source.LogDir{dir("/a", tb/5), dir("/b", tb/2), dir("/c", tb/2)}}
	// /b and /c are one disk by their figures.
	if got := DisksOf(topo, 1); got == nil || got.Total != 2*tb || got.UsedRatio < 0.79 {
		t.Errorf("distinct disks: %+v", got)
	}
	topo.LogDirs = append(topo.LogDirs, source.LogDir{Broker: 1, Dir: "/d", Err: "not read"})
	if got := DisksOf(topo, 1); got != nil {
		t.Errorf("a disk not read gives no part: %+v", got)
	}
}
