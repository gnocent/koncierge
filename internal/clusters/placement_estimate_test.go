package clusters

import (
	"testing"

	"koncierge/internal/placement"
)

func movePart(topic string, id, leader int32, size int64, from, to []int32) (placement.Partition, placement.Move) {
	return placement.Partition{Topic: topic, ID: id, Replicas: from, Leader: leader, Size: size},
		placement.Move{Topic: topic, Partition: id, From: from, To: to, Bytes: size*int64(len(to)-len(from)+0) + size*0}
}

// A drain of a broker whose partitions all lead from it: the broker that sends is what limits, not those that receive.
func TestEstimateTheLeaderThatSendsLimits(t *testing.T) {
	var pc placement.Cluster
	var list []placement.Move
	// Ten partitions of 100 MiB led by broker 1, each taking a copy to a different broker: nobody receives more than 100 MiB,
	// the leader sends 1,000 MiB.
	for i := range 10 {
		p, m := movePart("t", int32(i), 1, 100<<20, []int32{1, 20}, []int32{1, 30 + int32(i)})
		m.Bytes = 100 << 20
		pc.Partitions, list = append(pc.Partitions, p), append(list, m)
	}
	e := estimateOf(pc, list, 10<<20, 0)
	if e == nil || e.Direction != "out" || e.Broker != 1 || e.LowS != 100 || e.HighS != 0 || e.Share != 0 {
		t.Errorf("%+v", e)
	}
	// With the part of the throttle the last job held, the high bound follows.
	e = estimateOf(pc, list, 10<<20, 0.5)
	if e.LowS != 100 || e.HighS != 200 || e.Share != 0.5 {
		t.Errorf("%+v", e)
	}
}

// Many small partitions to one broker: the lots, five at a time every 5 s, are the longer.
func TestEstimateTheLotsCanBeTheLonger(t *testing.T) {
	var pc placement.Cluster
	var list []placement.Move
	for i := range 400 {
		p, m := movePart("t", int32(i), 1, 1024, []int32{1, 2}, []int32{1, 3})
		m.Bytes = 1024
		pc.Partitions, list = append(pc.Partitions, p), append(list, m)
	}
	e := estimateOf(pc, list, 50<<20, 0)
	// 400 moves received by broker 3, 5 at a time: 80 lots of 5 s.
	if e == nil || e.Direction != "lots" || e.LowS != 400 || e.LotsS != 400 {
		t.Errorf("%+v", e)
	}
}

func TestEstimateTheReceiverLimits(t *testing.T) {
	p, m := movePart("t", 0, 1, 500<<20, []int32{1, 2}, []int32{1, 3})
	m.Bytes = 500 << 20
	e := estimateOf(placement.Cluster{Partitions: []placement.Partition{p}}, []placement.Move{m}, 50<<20, 0)
	if e == nil || e.LowS != 10 || e.Direction == "lots" {
		t.Errorf("%+v", e)
	}
}

func TestEstimateOfAPlanThatCopiesNothing(t *testing.T) {
	p, m := movePart("t", 0, 1, 500<<20, []int32{1, 2}, []int32{2, 1})
	m.Bytes = 0
	if e := estimateOf(placement.Cluster{Partitions: []placement.Partition{p}}, []placement.Move{m}, 50<<20, 0); e != nil {
		t.Errorf("a change of order: %+v", e)
	}
	if e := estimateOf(placement.Cluster{}, nil, 50<<20, 0); e != nil {
		t.Errorf("no move: %+v", e)
	}
}

// On the simulator: a plan says its estimate, the job keeps it, and the floor of before is untouched.
func TestPlanSaysItsEstimateAndTheJobKeepsIt(t *testing.T) {
	r := rigWith(t, openCluster)
	r.slowJob(100_000, 0)
	var got struct {
		Items []moveJobOut `json:"items"`
	}
	if st := r.get("/api/v1/clusters/demo/moves", &got); st != 200 || len(got.Items) != 1 {
		t.Fatalf("%d %+v", st, got)
	}
	j := got.Items[0]
	if j.EstimateLow <= 0 || j.EstimateHigh != 0 {
		t.Errorf("a first job on a cluster has a floor and no high bound: %+v", j.MoveJob)
	}
	// A plan seen says it too.
	r.c.moves.Cancel(r.ctx, "alice", j.ID)
	r.finish(j.ID)
	topo := r.topology()
	tp := firstTopic(t, topo)
	var target []int32
	for _, b := range topo.Brokers {
		if b.ID != tp.Partitions[0].Replicas[0] {
			target = append(target, b.ID)
		}
	}
	zero := int32(0)
	p := r.plan(actionBody{Kind: actMove, Topic: tp.Name, Partition: &zero, From: tp.Partitions[0].Replicas[:1], Brokers: target})
	v := p.view(t)
	if v.Estimate == nil || v.Estimate.LowS < v.Seconds {
		t.Errorf("estimate %+v, floor %d", v.Estimate, v.Seconds)
	}
}

// A rebalance that stops at the ceiling says so in the preview (the bandeau, the warning, the spreads after the plan), and the job
// keeps it.
func TestARebalanceAtTheCeilingIsSaidPartialAndTheJobKeepsIt(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	topo := r.topology()
	// Everything on a few brokers makes a rebalance with many moves: take the plan of a drain of one broker as the control.
	was := rebalanceLimit
	t.Cleanup(func() { rebalanceLimit = was })
	rebalanceLimit = 1
	body := actionBody{Kind: actRebalance}
	p := r.plan(body)
	v := p.view(t)
	if len(v.Moves) == 0 {
		t.Skipf("the simulated cluster is balanced (%d brokers)", len(topo.Brokers))
	}
	if v.Partial == nil || v.Partial.Limit != 1 || !p.warns("plan_partial") || len(v.Criteria) == 0 {
		t.Fatalf("partial %+v, warnings %+v, criteria %d", v.Partial, p.Warnings, len(v.Criteria))
	}
	id := r.startJob(body)
	j, err := r.server.Store().MoveJobByID(r.ctx, "demo", id)
	if err != nil || !j.Partial {
		t.Errorf("job %+v %v", j, err)
	}
	rebalanceLimit = was
	r.c.moves.Cancel(r.ctx, "alice", id)
	r.finish(id)
	if v := r.plan(body).view(t); v.Partial != nil {
		t.Errorf("at the usual ceiling: %+v", v.Partial)
	}
}

// The high bound is the share of the throttle held by a comparable job, and never applies to the time of the lots; without one, the
// preview says why it has no high bound.
func TestEstimateHighBoundOnlyWhereTheShareSaysSomething(t *testing.T) {
	p, m := movePart("t", 0, 1, 500<<20, []int32{1, 2}, []int32{1, 3})
	m.Bytes = 500 << 20
	pc := placement.Cluster{Partitions: []placement.Partition{p}}
	if e := estimateOf(pc, []placement.Move{m}, 50<<20, 0); e == nil || e.HighS != 0 || e.NoHigh != "no_job" {
		t.Errorf("no comparable job: %+v", e)
	}
	if e := estimateOf(pc, []placement.Move{m}, 50<<20, 0.5); e == nil || e.HighS != 20 || e.NoHigh != "" {
		t.Errorf("a share: %+v", e)
	}
	var list []placement.Move
	for i := range 400 {
		_, small := movePart("t", int32(i), 1, 1024, []int32{1, 2}, []int32{1, 3})
		small.Bytes = 1024
		list = append(list, small)
	}
	if e := estimateOf(placement.Cluster{}, list, 50<<20, 0.5); e == nil || e.Direction != "lots" || e.HighS != 0 || e.Share != 0 || e.NoHigh != "lots" {
		t.Errorf("the lots take no share: %+v", e)
	}
}

func TestMeanBytesOfAPlan(t *testing.T) {
	if got := meanBytes([]placement.Move{{Bytes: 100}, {Bytes: 300}, {Bytes: 0}}); got != 200 {
		t.Errorf("mean %d", got)
	}
	if got := meanBytes(nil); got != 0 {
		t.Errorf("no move: %d", got)
	}
}

// The share a past job held serves a plan of the same kind and of partitions of a close size, and no other.
func TestHeldShareOfThePastServesOnlyAComparablePlan(t *testing.T) {
	r := rigWith(t, openCluster)
	id := r.slowJob(100_000, 14)
	r.c.moves.SetRate(r.ctx, "alice", id, 1<<30)
	r.finish(id)
	items, err := r.server.Store().MoveItems(r.ctx, id, "", 10, 0)
	if err != nil || len(items) == 0 {
		t.Fatalf("items %v %v", items, err)
	}
	size := items[0].Bytes
	if _, ok, err := r.c.moves.HeldShare(r.ctx, actMove, size); err != nil || !ok {
		t.Skipf("the job says no share (%v %v): too few readings on the simulator", ok, err)
	}
	for name, c := range map[string]struct {
		kind string
		size int64
	}{"another kind": {actDrain, size}, "larger partitions": {actMove, size / 5}, "smaller partitions": {actMove, size * 5}, "no size": {actMove, 0}} {
		if _, ok, _ := r.c.moves.HeldShare(r.ctx, c.kind, c.size); ok {
			t.Errorf("%s: a share is said", name)
		}
	}
}
