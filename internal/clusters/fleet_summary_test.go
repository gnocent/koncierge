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
	if storageOf(nil) != nil || storageOf([]source.LogDir{{Err: "offline"}}) != nil {
		t.Error("no room known")
	}
	st := storageOf([]source.LogDir{{Total: 1000, Usable: 400}, {Total: 1000, Usable: 900}, {Total: 500, Err: "x"}})
	if st == nil || st.Total != 2000 || st.Used != 700 {
		t.Errorf("%+v", st)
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
