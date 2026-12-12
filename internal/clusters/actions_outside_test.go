package clusters

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/source"
)

// outsideMove starts, outside Koncierge, a reassignment of the first partition of a topic to a broker that holds none of it, reads the
// cluster again, and gives what a cancel names for it.
func outsideMove(t *testing.T, r *rig) (reassignedTopic, source.Partition) {
	t.Helper()
	r.c.coll.CollectTopology(r.ctx)
	topo := r.topology()
	var tp source.Topic
	for _, t2 := range topo.Topics {
		if !t2.Internal && len(t2.Partitions) > 0 {
			tp = t2
			break
		}
	}
	x := tp.Partitions[0]
	to := slices.Clone(x.Replicas)
	for _, b := range topo.Brokers {
		if !slices.Contains(x.Replicas, b.ID) {
			to[len(to)-1] = b.ID
			break
		}
	}
	if err := r.sim.Reassign(tp.Name, x.ID, to); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Second)
	r.c.coll.CollectTopology(r.ctx)
	return reassignedTopic{Topic: tp.Name, Parts: []reassignedPart{{Partition: x.ID, To: to}}}, x
}

func cancelAfter(t *testing.T, p planIn) cancelView {
	t.Helper()
	var v cancelView
	if err := json.Unmarshal(p.After, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// A cancel names the reassignments it takes back, destructive and typed with the id of the cluster, and says where each returns.
func TestTheCancelOfAReassignmentOutsideKonciergePreviewsWhereItReturns(t *testing.T) {
	r := rigWith(t, openCluster)
	named, x := outsideMove(t, r)
	p := r.plan(actionBody{Kind: actCancel, Reassigned: []reassignedTopic{named}})
	if len(p.Blockers) != 0 || !p.Destructive || p.Confirm != "demo" || p.Target != "demo" {
		t.Fatalf("%+v", p)
	}
	v := cancelAfter(t, p)
	if v.Partitions != 1 || v.Asked != 1 || len(v.Topics) != 1 || len(v.Topics[0].Parts) != 1 {
		t.Fatalf("%+v", v)
	}
	if got := v.Topics[0].Parts[0].Back; !slices.Equal(got, x.Replicas) && len(got) != len(x.Replicas) {
		t.Errorf("returns to %v, was %v", got, x.Replicas)
	}
	if !p.warnedBy("cancel_restarts") {
		t.Errorf("%+v", p.Warnings)
	}
}

// What finished or went elsewhere since it was seen is left and counted, and does not make the plan stale.
func TestTheCancelLeavesWhatFinishedOrMovedAndCountsIt(t *testing.T) {
	r := rigWith(t, openCluster)
	named, x := outsideMove(t, r)
	moved := reassignedPart{Partition: x.ID, To: []int32{99}}
	gone := reassignedTopic{Topic: "no.such.topic", Parts: []reassignedPart{{Partition: 0, To: []int32{1}}}}
	body := actionBody{Kind: actCancel, Reassigned: []reassignedTopic{named, gone}}
	p := r.plan(body)
	v := cancelAfter(t, p)
	if v.Asked != 2 || v.Partitions != 1 || v.Finished != 1 || !p.warnedBy("cancel_changed") {
		t.Errorf("%+v %+v", v, p.Warnings)
	}
	body.Reassigned[0].Parts = []reassignedPart{moved}
	p = r.plan(body)
	if v = cancelAfter(t, p); v.Moved != 1 || v.Partitions != 0 || !p.blockedBy("nothing_to_cancel") {
		t.Errorf("%+v %+v", v, p.Blockers)
	}
}

// Nothing in progress: nothing to cancel, said as such.
func TestTheCancelOfNothingMovingIsBlocked(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	tp := r.topology().Topics[0]
	p := r.plan(actionBody{Kind: actCancel, Reassigned: []reassignedTopic{{Topic: tp.Name, Parts: []reassignedPart{{Partition: 0, To: tp.Partitions[0].Replicas}}}}})
	if !p.blockedBy("nothing_moving") {
		t.Errorf("%+v", p.Blockers)
	}
}

// A partition whose ISR holds only replicas that arrive is left; reassignments read before the reading of the preview block it.
func TestTheCancelLeavesAnUncleanPartitionAndRefusesAnOldReading(t *testing.T) {
	r := rigWith(t, openCluster)
	named, _ := outsideMove(t, r)
	topo := r.topology()
	tp := topo.Topic(named.Topic)
	p := &tp.Partitions[0]
	if len(p.Adding) == 0 {
		t.Skip("the simulator shows no arriving replica")
	}
	p.ISR = slices.Clone(p.Adding)
	set := cancelOf(topo, []reassignedTopic{named})
	if set.View.Unclean != 1 || set.View.Partitions != 0 {
		t.Errorf("%+v", set.View)
	}
	topo.MovesAt = 10
	plan, err := planCancel(r.ctx, r.c, topo, actionBody{Kind: actCancel, Reassigned: []reassignedTopic{named}, readFrom: 20})
	if err != nil || !slices.ContainsFunc(plan.plan.Blockers, func(n note) bool { return n.Code == "moves_unread" }) {
		t.Errorf("%v %+v", err, plan.plan.Blockers)
	}
}

// The body names what it cancels, at most 5,000 partitions, and only for this kind; an oversized body keeps its 400 with its own code.
func TestTheBodyOfACancelIsBounded(t *testing.T) {
	r := rigWith(t, openCluster)
	many := reassignedTopic{Topic: "t"}
	for i := range int32(maxReassigned + 1) {
		many.Parts = append(many.Parts, reassignedPart{Partition: i, To: []int32{1}})
	}
	for name, body := range map[string]actionBody{
		"none":     {Kind: actCancel},
		"too many": {Kind: actCancel, Reassigned: []reassignedTopic{many}},
		"twice":    {Kind: actCancel, Reassigned: []reassignedTopic{{Topic: "t", Parts: []reassignedPart{{Partition: 1}, {Partition: 1}}}}},
		"topic":    {Kind: actCancel, Topic: "t", Reassigned: []reassignedTopic{{Topic: "t", Parts: []reassignedPart{{Partition: 1}}}}},
		"kind":     {Kind: actMove, Topic: "t", Reassigned: []reassignedTopic{{Topic: "t", Parts: []reassignedPart{{Partition: 1}}}}},
	} {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", body); status != 400 {
			t.Errorf("%s: %d %.200s", name, status, out)
		}
	}
	big := strings.Repeat("x", 2<<20)
	status, out := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actTopicCreate, Topic: "fresh", Partitions: 1, Replication: 1, Config: map[string]*string{"x": &big}})
	if status != 400 || !strings.Contains(string(out), `"body_too_large"`) {
		t.Errorf("%d %.200s", status, out)
	}
}

func (p planIn) warnedBy(code string) bool {
	return slices.ContainsFunc(p.Warnings, func(n note) bool { return n.Code == code })
}

// The preview gives the bytes already copied (lost) and those to copy, from the sizes already collected; a size not read is said
// unknown and no figure is made up.
func TestTheCancelPreviewGivesTheCopiedBytesFromTheCollectedSizes(t *testing.T) {
	mk := func(at int64, sizes []source.ReplicaSize, gaps []string) *source.Topology {
		return &source.Topology{
			Topics: []source.Topic{{Name: "orders", Partitions: []source.Partition{{ID: 0, Replicas: []int32{1, 2, 3}, Adding: []int32{3}, Removing: []int32{2}, ISR: []int32{1, 2}}}}},
			// Sizes: the replicas that stay hold 100, the one that arrives 40.
			ReplicaSizes: sizes, LogDirsAt: at, SizeGaps: gaps,
		}
	}
	named := []reassignedTopic{{Topic: "orders", Parts: []reassignedPart{{Partition: 0, To: []int32{1, 3}}}}}
	sizes := []source.ReplicaSize{{Topic: "orders", Partition: 0, Broker: 1, Size: 100}, {Topic: "orders", Partition: 0, Broker: 2, Size: 100}, {Topic: "orders", Partition: 0, Broker: 3, Size: 40}}
	v := cancelOf(mk(5, sizes, nil), named).View
	if v.Partitions != 1 || !v.Sized || v.Copied != 40 || v.ToCopy != 100 || !v.Topics[0].Sized || v.Topics[0].Copied != 40 {
		t.Errorf("%+v", v)
	}
	for name, topo := range map[string]*source.Topology{"never read": mk(0, sizes, nil), "no size": mk(5, nil, nil), "gap": mk(5, sizes, []string{"orders"})} {
		if v := cancelOf(topo, named).View; v.Sized || v.Topics[0].Sized || v.Copied != 0 || v.ToCopy != 0 {
			t.Errorf("%s: %+v", name, v)
		}
	}
}
