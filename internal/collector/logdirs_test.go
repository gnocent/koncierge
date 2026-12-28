package collector

import (
	"slices"
	"testing"
	"time"

	"koncierge/internal/sim"
	"koncierge/internal/source"
)

// A log directory that fails does not take the size of its topics with it: the replicas it no longer lists keep
// their last size, the series of the sizes goes on and the history keeps its rows. After a restart of Koncierge during
// the failure the last sizes are lost: the topics that have a replica there are told without a size (a gap, not a fall),
// until the directory is back.
func TestSizesGoOnWithALogDirOffline(t *testing.T) {
	r := newRig(t)
	r.sim = sim.NewSpec(sim.Spec{Seed: 5, SecondLogDir: true, Topics: []sim.TopicSpec{
		{Name: "orders", Partitions: 24, RateMsgsPerSec: 200},
		{Name: "events", Partitions: 12, RateMsgsPerSec: 100},
	}}, r.clk)
	r.coll = New(r.cfg, r.sim, r.hist, Options{Clock: r.clk})
	r.run(8)
	rowsOf := func() int { // the replica sizes the history holds now
		topo, _, err := r.hist.StateAt(r.ctx, r.clk.Now().UnixMilli())
		if err != nil || topo == nil {
			t.Fatalf("StateAt: %v %v", topo, err)
		}
		return len(topo.ReplicaSizes)
	}
	size := func(topic string) (at, v int64) {
		at, v, _ = r.coll.aggTopicBytes.Last(topic)
		return at, v
	}
	_, before := size("orders")
	rows := rowsOf()
	if before == 0 || rows == 0 {
		t.Fatalf("size %d, %d rows", before, rows)
	}

	if err := r.sim.SetLogDirOffline(1); err != nil {
		t.Fatal(err)
	}
	r.run(8)
	topo := r.coll.Latest().Topology
	if len(topo.SizeGaps) != 0 || len(topo.Errors) != 0 {
		t.Errorf("gaps %v, errors %v", topo.SizeGaps, topo.Errors)
	}
	if _, v := size("orders"); v <= before { // it grows with the production
		t.Errorf("the size of orders stopped or fell: %d, was %d", v, before)
	}
	if got := rowsOf(); got != rows {
		t.Errorf("%d rows of replica sizes, was %d", got, rows)
	}
	kept := 0
	for _, tp := range topo.Topics {
		for _, p := range tp.Partitions {
			if slices.Contains(p.Offline, 1) {
				if !slices.ContainsFunc(topo.ReplicaSizes, func(s source.ReplicaSize) bool { return s.Topic == tp.Name && s.Partition == p.ID && s.Broker == 1 }) {
					t.Fatalf("%s/%d: the offline replica has no size", tp.Name, p.ID)
				}
				kept++
			}
		}
	}
	if kept == 0 {
		t.Fatal("no offline replica")
	}

	// A restart during the failure: nothing is known of the replicas of the directory.
	r.open()
	r.coll = New(r.cfg, r.sim, r.hist, Options{Clock: r.clk})
	r.run(2)
	topo = r.coll.Latest().Topology
	if !slices.Contains(topo.SizeGaps, "orders") {
		t.Fatalf("gaps after the restart: %v", topo.SizeGaps)
	}
	if _, _, ok := r.coll.aggTopicBytes.Last("orders"); ok {
		t.Error("a size is told for a topic with replicas of unknown size")
	}
	if got := rowsOf(); got != rows {
		t.Errorf("%d rows of replica sizes after the restart, was %d", got, rows)
	}

	if err := r.sim.SetLogDirOnline(1); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	if topo = r.coll.Latest().Topology; len(topo.SizeGaps) != 0 {
		t.Errorf("gaps once back: %v", topo.SizeGaps)
	}
	if _, v, ok := r.coll.aggTopicBytes.Last("orders"); !ok || v < before {
		t.Errorf("size once back: %d %v, was %d", v, ok, before)
	}
}

// The sizes of the reading of the log directories before are kept beside the latest: replaced only when the sizes are read again,
// absent at the first reading.
func TestSizesBeforeIsTheReadingBeforeAndOnlyWhenTheSizesAreReadAgain(t *testing.T) {
	r := newRig(t)
	r.coll.CollectTopology(r.ctx)
	first := r.coll.Latest()
	if first.SizesBefore != nil || first.SizesBeforeAt != 0 || first.Topology.LogDirsAt == 0 {
		t.Fatalf("first reading: before %d sizes at %d", len(first.SizesBefore), first.SizesBeforeAt)
	}
	r.coll.CollectTopology(r.ctx) // the clock has not moved: the sim dates its sizes at each reading, so it is the same reading
	if got := r.coll.Latest(); got.SizesBefore != nil {
		t.Errorf("same date, sizes before: %d", len(got.SizesBefore))
	}
	r.clk.Advance(time.Minute)
	r.coll.CollectTopology(r.ctx)
	second := r.coll.Latest()
	if second.SizesBeforeAt != first.Topology.LogDirsAt || len(second.SizesBefore) != len(first.Topology.ReplicaSizes) || len(second.SizesBefore) == 0 {
		t.Fatalf("second reading: before at %d (want %d), %d sizes", second.SizesBeforeAt, first.Topology.LogDirsAt, len(second.SizesBefore))
	}
	r.clk.Advance(time.Minute)
	r.coll.CollectTopology(r.ctx)
	if third := r.coll.Latest(); third.SizesBeforeAt != second.Topology.LogDirsAt {
		t.Errorf("third reading: before at %d, want %d", third.SizesBeforeAt, second.Topology.LogDirsAt)
	}
}

// Only a broker read at both readings is steady: not one that has just come back.
func TestSizesSteadyLeavesOutABrokerNotReadAtBoth(t *testing.T) {
	r := newRig(t)
	read := func() Snapshot {
		r.clk.Advance(time.Minute)
		r.coll.CollectTopology(r.ctx)
		return r.coll.Latest()
	}
	first := read()
	id := first.Topology.Brokers[0].ID
	if got := read(); !slices.Contains(got.SizesSteady, id) {
		t.Fatalf("steady: %v", got.SizesSteady)
	}
	if err := r.sim.BrokerDown(id); err != nil {
		t.Fatal(err)
	}
	read()
	if err := r.sim.BrokerUp(id); err != nil {
		t.Fatal(err)
	}
	if got := read(); slices.Contains(got.SizesSteady, id) || len(got.SizesSteady) == 0 {
		t.Errorf("just back: %v", got.SizesSteady)
	}
}
