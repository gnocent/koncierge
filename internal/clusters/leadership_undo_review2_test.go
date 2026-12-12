package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/placement"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// F3a review 2, N7 to N9: the guards of the undo of an ordinary job.
func TestUndoGuardsOfAnOrdinaryJob(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	away := r.topology().Brokers[0].ID
	id := r.startJob(actionBody{Kind: actLeaders, Away: []int32{away}})
	if j := r.finish(id); j.State != store.MoveDone {
		t.Fatalf("%+v", j)
	}
	r.c.coll.CollectTopology(r.ctx)
	topo := copyOf(t, r.topology())
	open, err := r.c.openDemotions(r.ctx, topo)
	if err != nil || len(open) != 1 {
		t.Fatalf("%v %v", open, err)
	}
	var ref source.PartitionRef
	for k := range open[0].parts {
		ref = k
	}
	var x source.Partition
	for _, tp := range topo.Topics {
		for _, y := range tp.Partitions {
			if (source.PartitionRef{Topic: tp.Name, Partition: y.ID}) == ref {
				x = y
			}
		}
	}
	if len(x.Replicas) < 3 || x.Replicas[0] == away || !slices.Contains(x.Replicas, away) {
		t.Fatalf("not the shape expected: %+v", x)
	}
	rev := slices.Clone(x.Replicas)
	slices.Reverse(rev)
	// From has the away broker first, To is the order now: the undo of a reordering that would make it first again.
	from := append([]int32{away}, slices.DeleteFunc(slices.Clone(x.Replicas), func(b int32) bool { return b == away })...)
	moveBack := placement.Move{Topic: ref.Topic, Partition: ref.Partition, From: from, To: x.Replicas}
	blocked := func(job store.MoveJob, m placement.Move, chosen bool) *prepared {
		p := &prepared{}
		if err := r.c.guardBackOpen(r.ctx, job, topo, []placement.Move{m}, chosen, p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	// N9: an undo of an equalising of the leaders (a placement.leaders job without away) is not exempted.
	if p := blocked(store.MoveJob{Kind: actLeaders, Request: []byte(`{}`)}, moveBack, false); len(p.plan.Blockers) == 0 {
		t.Error("N9: the undo of an ordinary leaders job gives an away broker first and is not blocked")
	}
	// N8: a partition that is not as the job left it is skipped by the undo: no concern of the guard.
	changed := placement.Move{Topic: ref.Topic, Partition: ref.Partition, From: from, To: rev}
	if p := blocked(store.MoveJob{Kind: actMove}, changed, false); len(p.plan.Blockers) != 0 {
		t.Errorf("N8: a partition changed since blocks the undo: %+v", p.plan.Blockers)
	}
	if p := blocked(store.MoveJob{Kind: actMove}, changed, true); len(p.plan.Blockers) == 0 {
		t.Error("N8: a partition picked is still guarded")
	}
	// N7: an old first replica out of the ISR is left out and counted on an ordinary undo, never a blocker.
	topo2 := copyOf(t, topo)
	for ti := range topo2.Topics {
		for pi := range topo2.Topics[ti].Partitions {
			if y := &topo2.Topics[ti].Partitions[pi]; (source.PartitionRef{Topic: topo2.Topics[ti].Name, Partition: y.ID}) == ref {
				y.ISR = slices.DeleteFunc(slices.Clone(y.ISR), func(b int32) bool { return b == from[0] })
			}
		}
	}
	p := &prepared{}
	done := []placement.Move{moveBack}
	if err := r.c.guardBack(store.MoveJob{Kind: actMove}, topo2, &done, false, false, p); err != nil {
		t.Fatal(err)
	}
	if len(p.plan.Blockers) != 0 || len(p.plan.Warnings) != 1 || p.plan.Warnings[0].Code != "undo_not_ready" || len(done) != 0 {
		t.Errorf("N7: blockers %+v warnings %+v done %d", p.plan.Blockers, p.plan.Warnings, len(done))
	}
}
