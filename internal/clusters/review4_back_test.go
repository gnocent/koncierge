package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/placement"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// F3a review 4, 3: the undo of an open demotion exempts every partition of it that no more recent open demotion claims, also
// one whose order changed since (so out of its parts) and that the operator picks one by one.
func TestReview4TheUndoOfADemotionExemptsItsPartitionsWhoseOrderChanged(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	away := r.topology().Brokers[0].ID
	r.finish(r.startJob(actionBody{Kind: actLeaders, Away: []int32{away}}))
	r.c.coll.CollectTopology(r.ctx)
	topo := r.topology()
	open, err := r.c.openDemotions(r.ctx, topo)
	if err != nil || len(open) != 1 {
		t.Fatalf("%v %v", open, err)
	}
	// A partition of the job that is no more one of its parts (its order changed since).
	ref := source.PartitionRef{Topic: topo.Topics[0].Name, Partition: 9999}
	delete(open[0].parts, ref)
	move := []placement.Move{{Topic: ref.Topic, Partition: ref.Partition, From: []int32{away, 2, 3}, To: []int32{2, away, 3}}}
	p := &prepared{}
	job := store.MoveJob{Kind: actLeaders, ID: open[0].Job, Request: jsonOf(t, demoteRequest{Away: []int32{away}})}
	if err := r.c.guardBackOpen(r.ctx, job, topo, move, true, p); err != nil || len(p.plan.Blockers) != 0 {
		t.Errorf("a partition of the demotion picked one by one is blocked: %v %+v", err, p.plan.Blockers)
	}
}

// F3a review 4, 7: out of a pick one by one, the partitions that a more recent open demotion laid are left and counted, the rest
// of the undo goes back (it was blocked as a whole).
func TestReview4TheUndoLeavesWhatAMoreRecentDemotionLaid(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	first := r.topology().Brokers[0].ID
	a := r.startJob(actionBody{Kind: actLeaders, Away: []int32{first}})
	r.finish(a)
	r.c.coll.CollectTopology(r.ctx)
	open, err := r.c.openDemotions(r.ctx, r.topology())
	if err != nil || len(open) != 1 {
		t.Fatalf("%v %v", open, err)
	}
	// One partition (p) is picked and given back, then a new demotion of the same broker lays the same order on it again: it
	// is now that of the more recent job, while the first stays open for the rest.
	var ref source.PartitionRef
	for k := range open[0].parts {
		ref = k
		break
	}
	r.finish(r.startJob(actionBody{Kind: actUndo, Job: a, Parts: []topicParts{{Topic: ref.Topic, Partitions: []int32{ref.Partition}}}}))
	r.c.coll.CollectTopology(r.ctx)
	b := r.startJob(actionBody{Kind: actLeaders, Away: []int32{first}})
	r.finish(b)
	r.c.coll.CollectTopology(r.ctx)
	all, err := r.c.openDemotions(r.ctx, r.topology())
	if err != nil || len(all) != 2 || all[0].Job != b || !all[0].parts[ref] || !all[1].parts[ref] && all[1].Open == 0 {
		t.Fatalf("%+v %v", all, err)
	}
	p := r.plan(actionBody{Kind: actUndo, Job: a})
	left := noteDetail(p.Warnings, "undo_claimed")
	if left == "" || hasNote(p.Blockers, "demotion_overlaps") {
		t.Fatalf("the partitions of the newer demotion are not left: warnings %+v blockers %+v", p.Warnings, p.Blockers)
	}
	if left != "1" {
		t.Errorf("%s left, want 1 (the partition the newer demotion laid again)", left)
	}
}

// F3a review 4, 6: a return whose every partition is left out at the execution (the first replica to lay left the ISR) starts no
// job: no_change, as for an empty plan.
func TestReview4AReturnOfNothingIsNoChange(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	ids := []int32{r.topology().Brokers[0].ID, r.topology().Brokers[1].ID}
	a := r.startJob(actionBody{Kind: actLeaders, Away: ids})
	r.finish(a)
	r.c.coll.CollectTopology(r.ctx)
	seen := r.plan(actionBody{Kind: actUndo, Job: a, ReadyOnly: true})
	topo := copyOf(t, r.topology())
	for i := range topo.Topics {
		for j := range topo.Topics[i].Partitions {
			x := &topo.Topics[i].Partitions[j]
			x.ISR = slices.DeleteFunc(slices.Clone(x.ISR), func(b int32) bool { return slices.Contains(ids, b) })
		}
	}
	p, err := planMoves(r.ctx, r.c, topo, actionBody{Kind: actUndo, Job: a, ReadyOnly: true, seen: seen.Fingerprint})
	if err != nil {
		t.Fatal(err)
	}
	if !hasNote(p.plan.Blockers, "no_change") {
		t.Errorf("a return of nothing is announced as started: %+v", p.plan.Blockers)
	}
}
