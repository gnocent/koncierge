package clusters

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"koncierge/internal/moves"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

func reassignmentOf(t *testing.T, ops []FleetOperation) FleetOperation {
	t.Helper()
	for _, op := range ops {
		if op.Kind == OpReassignment {
			return op
		}
	}
	t.Fatalf("no reassignment among %+v", ops)
	return FleetOperation{}
}

// The line of a reassignment that Koncierge runs says when it should end, as an estimate; the page of the job gives the same end.
func TestFleetOperationOfAJobSaysItsEstimatedEnd(t *testing.T) {
	r := rigWith(t, openCluster)
	id := r.slowJob(100_000, 8)
	r.c.coll.CollectTopology(r.ctx)
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	op := reassignmentOf(t, r.c.fleetNow().Operations)
	if op.Job != id || op.External || op.ETAState != moves.ETARunning || op.EndMs <= r.clk.Now().UnixMilli() || op.EndLowMs > op.EndMs || op.EndHighMs < op.EndMs {
		t.Errorf("operation: %+v", op)
	}
	var page struct {
		Progress *MoveProgress `json:"progress"`
	}
	if st := r.get("/api/v1/clusters/demo/moves/"+fmt.Sprint(id), &page); st != 200 || page.Progress.ETA == nil || page.Progress.ETA.EndMs != op.EndMs {
		t.Errorf("the page says %+v, the home %d", page.Progress, op.EndMs)
	}
	// Paused: the end is suspended, said as such.
	if err := r.c.moves.Pause(r.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Second)
	r.c.coll.CollectTopology(r.ctx)
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	if op := reassignmentOf(t, r.c.fleetNow().Operations); op.ETAState != moves.ETAPaused || op.EndMs != 0 {
		t.Errorf("paused: %+v", op)
	}
}

// A move that Koncierge did not start says so, and no end.
func TestFleetOperationOfAMoveFromElsewhereSaysItIsExternal(t *testing.T) {
	r := newRig(t)
	r.run(2)
	topo := r.c.coll.Latest().Topology
	var name string
	for _, t2 := range topo.Topics {
		if !t2.Internal {
			name = t2.Name
			break
		}
	}
	tp := topo.Topic(name)
	x := tp.Partitions[0]
	var spare int32 = -1
	for _, b := range topo.Brokers {
		if !slices.Contains(x.Replicas, b.ID) {
			spare = b.ID
		}
	}
	to := slices.Clone(x.Replicas)
	to[len(to)-1] = spare
	if err := r.sim.Reassign(name, x.ID, to); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Second)
	r.c.coll.CollectTopology(r.ctx)
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	op := reassignmentOf(t, r.c.fleetNow().Operations)
	if !op.External || op.Job != 0 || op.EndMs != 0 || op.ETAState != moves.ETAMeasuring || op.Percent != nil {
		t.Errorf("operation: %+v", op)
	}
}

// The end of a move from elsewhere is one figure: the page of the moves, the operations under way and the fleet say the same.
func TestAMoveFromElsewhereHasTheSameEndEverywhere(t *testing.T) {
	r := newRig(t)
	r.run(2)
	topo := r.c.coll.Latest().Topology
	var name string
	for _, t2 := range topo.Topics {
		if !t2.Internal {
			name = t2.Name
			break
		}
	}
	x := topo.Topic(name).Partitions[0]
	var spare int32 = -1
	for _, b := range topo.Brokers {
		if !slices.Contains(x.Replicas, b.ID) {
			spare = b.ID
		}
	}
	to := slices.Clone(x.Replicas)
	to[len(to)-1] = spare
	if err := r.sim.Reassign(name, x.ID, to); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Second)
	r.c.coll.CollectTopology(r.ctx)
	cur := r.c.coll.Latest().Topology
	// Three earlier readings of the copy, 20 s apart, 100 bytes more each time.
	item := []store.MoveItem{{Topic: name, Partition: x.ID, Before: x.Replicas, After: to, Bytes: 100_000, State: store.ItemMoving}}
	for i, got := range []int64{100, 200, 300} {
		at := cur.LogDirsAt - int64(4-i)*20_000
		r.c.outside.Note(at, item, item, []source.ReplicaSize{{Topic: name, Partition: x.ID, Broker: spare, Size: got}}, nil)
	}
	out, err := r.c.outsideRun(r.ctx, cur, true, false)
	if err != nil || out.ETA == nil {
		t.Fatalf("%v %+v", err, out.ETA)
	}
	w, err := r.c.workOf(r.ctx, cur)
	if err != nil || len(w) != 1 || w[0].EndMs != out.ETA.EndMs || w[0].ETAState != out.ETA.State {
		t.Errorf("operations: %v %+v against %+v", err, w, out.ETA)
	}
	op := reassignmentOf(t, r.c.operationsOf(r.ctx, cur))
	if op.EndMs != out.ETA.EndMs || op.ETAState != out.ETA.State || op.EndLowMs != out.ETA.EndLowMs || op.EndHighMs != out.ETA.EndHighMs {
		t.Errorf("fleet: %+v against %+v", op, out.ETA)
	}
	if out.ETA.State != moves.ETARunning || out.ETA.EndMs == 0 {
		t.Errorf("the readings say a speed: %+v", out.ETA)
	}
}
