package clusters

import (
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// A group is absorbing its lag when it reads faster than its topic is written, and the time it needs is a minute or
// more; a shorter one, a group that does not catch up and one without lag are not.
func TestResorbingOfTheGroupsThatCatchUp(t *testing.T) {
	topo := &source.Topology{
		Topics: []source.Topic{{Name: "orders", Partitions: make([]source.Partition, 2)}, {Name: "logs", Partitions: make([]source.Partition, 2)}},
		Groups: []source.Group{
			{Name: "slow", Type: "classic", State: "Stable", Members: []source.Member{{ID: "m"}}},
			{Name: "quick", Type: "classic", State: "Stable", Members: []source.Member{{ID: "m"}}},
			{Name: "behind", Type: "classic", State: "Stable", Members: []source.Member{{ID: "m"}}},
		},
	}
	topo.Sort()
	in := diag.Input{Topology: topo, Rates: map[string]float64{"orders": 10, "logs": 50}, Lags: []diag.GroupLag{
		{Group: "slow", Topic: "orders", Lag: 6000, Rate: 60}, // 120 s
		{Group: "quick", Topic: "orders", Lag: 100, Rate: 60}, // 2 s: gone before it is read
		{Group: "behind", Topic: "logs", Lag: 9000, Rate: 20}, // reads less than is written
	}}
	got := resorbingOf(&in)
	if len(got) != 1 || got[0].Group != "slow" || got[0].Lag != 6000 || got[0].ETAMs != 120000 || got[0].Topic != "orders" || got[0].Read == nil || *got[0].Read != 60 {
		t.Fatalf("%+v", got)
	}
}

// The rates leave out the internal topics; none is given before the offsets were read twice.
func TestRatesOfTheSummary(t *testing.T) {
	topo := &source.Topology{Topics: []source.Topic{{Name: "orders"}, {Name: "__consumer_offsets", Internal: true}}}
	topo.Sort()
	in := diag.Input{Topology: topo, Rates: map[string]float64{"orders": 30, "__consumer_offsets": 5}, Lags: []diag.GroupLag{{Group: "g", Rate: 12}, {Group: "h", Rate: 3}}}
	p, r := ratesOf(topo, &in)
	if p == nil || *p != 30 || r == nil || *r != 15 {
		t.Errorf("%v %v", p, r)
	}
	if p, r := ratesOf(topo, &diag.Input{Topology: topo}); p != nil || r != nil {
		t.Errorf("unmeasured: %v %v", p, r)
	}
}

func TestStorageOfTheLogDirs(t *testing.T) {
	of := func(dirs ...source.LogDir) *FleetStorage { return storageOf(&source.Topology{LogDirs: dirs}) }
	if of() != nil || of(source.LogDir{Err: "offline"}) != nil {
		t.Error("no room known")
	}
	st := of(source.LogDir{Broker: 1, Dir: "/a", Total: 1000, Usable: 400}, source.LogDir{Broker: 1, Dir: "/b", Total: 1000, Usable: 900}, source.LogDir{Broker: 1, Dir: "/c", Total: 500, Err: "x"},
		// Two directories of one disk count once; the same figures on another broker are another disk.
		source.LogDir{Broker: 2, Dir: "/a", Total: 1000, Usable: 400}, source.LogDir{Broker: 2, Dir: "/a/b", Total: 1000, Usable: 400})
	if st == nil || st.Total != 3000 || st.Used != 1300 {
		t.Errorf("%+v", st)
	}
}

// The map says the messages a second of the cluster as the fleet does, with no agent; before two readings of the offsets, nothing.
func TestTheMapSaysTheMessagesOfTheFleet(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: demo\n")
	var m struct{ Rates *mapRates }
	r.run(1)
	if st := r.get("/api/v1/clusters/demo/map", &m); st != 200 || m.Rates != nil {
		t.Fatalf("after one reading: %d %+v, want no rate", st, m.Rates)
	}
	r.run(3)
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	s := r.c.fleetNow().Summary
	if st := r.get("/api/v1/clusters/demo/map", &m); st != 200 || m.Rates == nil || m.Rates.Produce == 0 || m.Rates.Read == nil || *m.Rates.Read == 0 {
		t.Fatalf("%d %+v, want what is written and read", st, m.Rates)
	}
	if m.Rates.Produce != *s.Produce || *m.Rates.Read != *s.Read || m.Rates.ReadPartial != s.ReadPartial || m.Rates.ProducePartial {
		t.Errorf("the map says %+v, the fleet %v and %v (partial %v)", m.Rates, *s.Produce, *s.Read, s.ReadPartial)
	}
}

// The summary of a cluster read: its racks, replication, version of metadata and the figures of the last topology, all
// from the memo; the preset kafka4 is KRaft.
func TestSummaryInTheMemo(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: kafka4\n")
	r.run(4)
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	s := r.c.fleetNow().Summary
	if s.Racks == 0 || s.Replication < 1 || s.Version == "" || s.Storage == nil || s.Produce == nil || s.Read == nil {
		t.Errorf("%+v", s)
	}
	if s.Connect != nil {
		t.Errorf("no Connect declared: %+v", s.Connect)
	}
	// the plain preset has none of a version of metadata
	plain := newRig(t)
	plain.run(4)
	if _, _, err := plain.c.liveIssues(plain.ctx); err != nil {
		t.Fatal(err)
	}
	if v := plain.c.fleetNow().Summary.Version; v != "" {
		t.Errorf("version: %q", v)
	}
}

// The factor is read on the partitions shown beside it: the internal topics (50 partitions of 3 copies) do not move it.
func TestReplicationOfLeavesTheInternalTopicsOut(t *testing.T) {
	two := []source.Partition{{Replicas: []int32{1, 2}}, {Replicas: []int32{1, 2}}, {Replicas: []int32{1, 2}}}
	internal := make([]source.Partition, 50)
	for i := range internal {
		internal[i] = source.Partition{Replicas: []int32{1, 2, 3}}
	}
	topo := &source.Topology{Topics: []source.Topic{{Name: "a", Partitions: two}, {Name: "__consumer_offsets", Internal: true, Partitions: internal}}}
	if got := replicationOf(topo); got != 2 {
		t.Errorf("replication %v, want 2", got)
	}
}
