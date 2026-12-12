package clusters

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"koncierge/internal/moves"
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
	if !op.External || op.Job != 0 || op.EndMs != 0 || op.ETAState != "" || op.Percent != nil {
		t.Errorf("operation: %+v", op)
	}
}
