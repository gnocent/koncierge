package clusters

import (
	"slices"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// A reassignment under way and a throttle are operations: the home screen lists them, counts nothing for them and
// makes no action of them; the route of the problems of the cluster says them too, and keeps its own problem.
func TestOperationsAreNeitherCountedNorActions(t *testing.T) {
	r := newRig(t)
	r.run(2)
	topo := r.c.coll.Latest().Topology
	tp := topo.Topics[0]
	for _, t2 := range topo.Topics {
		if !t2.Internal {
			tp = t2
			break
		}
	}
	x := tp.Partitions[0]
	var spare int32 = -1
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
	if err := r.sim.ThrottleBrokers(r.ctx, []int32{topo.Brokers[0].ID, topo.Brokers[1].ID}, 50_000_000); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Second)
	r.c.coll.CollectTopology(r.ctx)
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	m := r.c.fleetNow()
	var move, throttle *FleetOperation
	for i := range m.Operations {
		switch m.Operations[i].Kind {
		case OpReassignment:
			move = &m.Operations[i]
		case OpThrottle:
			throttle = &m.Operations[i]
		}
	}
	if move == nil || move.Partitions != 1 || move.Topics != 1 || move.Percent != nil || move.Job != 0 {
		t.Errorf("reassignment: %+v (a move that Koncierge did not start says no progress)", m.Operations)
	}
	if throttle == nil || throttle.Rate != 50_000_000 || len(throttle.Brokers) != 2 {
		t.Errorf("throttle: %+v", m.Operations)
	}
	// the memo keeps the problem, as a line of the class operation: no count, no action
	var kept bool
	for _, fi := range m.Issues {
		if fi.Kind == diag.KindReassignment {
			kept = fi.Class == ClassOperation
		}
	}
	if !kept {
		t.Error("the reassignment is not an operation in the memo")
	}
	if got := actionsOf(r.ctx, nil, fleetEntry{m: m, item: fleetItem{ID: "demo", State: StateOK}}); slices.ContainsFunc(got, func(a FleetAction) bool { return a.Kind == diag.KindReassignment }) {
		t.Errorf("an operation is an action: %+v", got)
	}
	if blk := r.c.blockOf(r.ctx, true); len(blk.Operations) != 2 || slices.ContainsFunc(blk.Lines, func(l FleetIssue) bool { return l.Kind == diag.KindReassignment }) {
		t.Errorf("block: %+v", blk)
	}
	// the panel of the cluster: its problem, and the operations
	var out struct {
		Items      []diag.Issue     `json:"items"`
		Operations []FleetOperation `json:"operations"`
	}
	if st := r.get("/api/v1/clusters/demo/issues", &out); st != 200 || len(out.Operations) != 2 || !slices.ContainsFunc(out.Items, func(i diag.Issue) bool { return i.Kind == diag.KindReassignment }) {
		t.Errorf("issues: %d %+v", st, out)
	}
	if st := r.get("/api/v1/clusters/demo/issues?at="+time.UnixMilli(topo.At).UTC().Format(time.RFC3339), &out); st != 200 {
		t.Errorf("a date: %d", st)
	}
}

func TestOperationsOfAQuietCluster(t *testing.T) {
	r := newRig(t)
	r.run(2)
	if ops := r.c.operationsOf(r.ctx, r.c.coll.Latest().Topology); ops == nil || len(ops) != 0 {
		t.Errorf("%+v", ops)
	}
	if ops := r.c.operationsOf(r.ctx, (*source.Topology)(nil)); ops == nil || len(ops) != 0 {
		t.Errorf("no topology: %+v", ops)
	}
}
