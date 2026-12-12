package clusters

import (
	"slices"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/moves"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The panel reads the capture and the store: a reassignment and a throttle that Koncierge did not start are listed, and the route
// answers for a cluster without any.
func TestOutsideRouteListsWhatKonciergeDidNotStart(t *testing.T) {
	r := newRig(t)
	r.run(2)
	var none diag.Outside
	if st := r.get("/api/v1/clusters/demo/moves/outside", &none); st != 200 || none.MovePartitions != 0 || none.ThrottleTopics != 0 || len(none.Brokers) != 0 || none.Moves == nil {
		t.Fatalf("quiet cluster: %d %+v", st, none)
	}
	topo := r.c.coll.Latest().Topology
	var tp source.Topic
	for _, t2 := range topo.Topics {
		if !t2.Internal {
			tp = t2
			break
		}
	}
	x := tp.Partitions[0]
	spare := int32(-1)
	for _, b := range topo.Brokers {
		if !slices.Contains(x.Replicas, b.ID) {
			spare = b.ID
		}
	}
	if spare < 0 {
		t.Skip("no broker to move to")
	}
	to := slices.Clone(x.Replicas)
	to[len(to)-1] = spare
	if err := r.sim.Reassign(tp.Name, x.ID, to); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.ThrottleBrokers(r.ctx, []int32{topo.Brokers[0].ID}, 50_000_000); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Second)
	r.c.coll.CollectTopology(r.ctx)
	var got diag.Outside
	if st := r.get("/api/v1/clusters/demo/moves/outside", &got); st != 200 || got.MovePartitions != 1 || len(got.Moves) != 1 || got.Moves[0].Topic != tp.Name || len(got.Brokers) != 1 || got.Brokers[0].ID != topo.Brokers[0].ID {
		t.Errorf("outside: %d %+v", st, got)
	}
	if st := r.get("/api/v1/clusters/demo/moves/outside?all=1", &got); st != 200 || len(got.Moves) != 1 {
		t.Errorf("all: %d", st)
	}
}

// A finished job that left a throttle is read however old it is; one that left nothing is not read once every reading is newer.
func TestAJobThatLeftAThrottleIsReadWhateverItsAge(t *testing.T) {
	left := store.MoveJob{State: store.MoveDone, Ended: 100, Reason: moves.ReasonThrottleLeft + ":a,b"}
	plain := store.MoveJob{State: store.MoveDone, Ended: 100}
	if !readJob(left, 500) || readJob(plain, 500) || !readJob(plain, 50) || !readJob(store.MoveJob{State: store.MoveRunning, Ended: 0}, 500) {
		t.Error("readJob")
	}
}
