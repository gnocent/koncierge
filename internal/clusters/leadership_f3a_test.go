package clusters

import (
	"errors"
	"slices"
	"testing"

	"koncierge/internal/placement"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// ledByAway sets, on a copy of the capture, the leader of one partition to the away broker.
func ledByAway(topo *source.Topology, ref source.PartitionRef, away int32) {
	for ti := range topo.Topics {
		for pi := range topo.Topics[ti].Partitions {
			if x := &topo.Topics[ti].Partitions[pi]; (source.PartitionRef{Topic: topo.Topics[ti].Name, Partition: x.ID}) == ref {
				x.Leader = away
			}
		}
	}
}

// pendingJob writes a job of demotion whose items are all pending: it has taken nothing yet.
func (r *rig) pendingJob(away int32, refs ...source.PartitionRef) int64 {
	r.t.Helper()
	var items []store.MoveItem
	for _, ref := range refs {
		for _, tp := range r.topology().Topics {
			for _, x := range tp.Partitions {
				if (source.PartitionRef{Topic: tp.Name, Partition: x.ID}) == ref {
					items = append(items, store.MoveItem{Topic: ref.Topic, Partition: ref.Partition, Before: x.Replicas, After: x.Replicas})
				}
			}
		}
	}
	id, err := r.c.moves.Store().CreateMoveJob(r.ctx, store.MoveJob{Cluster: r.c.Cfg.ID, Kind: actLeaders, Request: jsonOf(r.t, demoteRequest{Away: []int32{away}})}, items)
	if err != nil {
		r.t.Fatal(err)
	}
	return id
}

// Finding 1: the leaders of the away brokers on the items not done yet (pending) are held, never "0".
func TestLeadershipAwayHoldsTheLeadersOfThePendingItems(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	away := r.topology().Brokers[0].ID
	tp := r.topology().Topics[0]
	ref := source.PartitionRef{Topic: tp.Name, Partition: tp.Partitions[0].ID}
	id := r.pendingJob(away, ref)
	topo := copyOf(t, r.topology())
	ledByAway(topo, ref, away)
	open, err := r.c.openDemotions(r.ctx, topo)
	if err != nil || len(open) != 1 || open[0].Job != id || open[0].Held != 1 {
		t.Fatalf("%+v %v", open, err)
	}
	// Finding 19: the leaders of the away brokers in all, those that no job holds included.
	if n := awayLeaders(topo, open); n < 1 {
		t.Errorf("away leaders %d", n)
	}
}

// Finding 9: a partition belongs to the latest job that has it, never counted for two.
func TestLeadershipAwayAttributesAPartitionToTheLatestJob(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	away := r.topology().Brokers[0].ID
	first := r.startJob(actionBody{Kind: actLeaders, Away: []int32{away}})
	r.finish(first)
	r.c.coll.CollectTopology(r.ctx)
	topo := copyOf(t, r.topology())
	open, err := r.c.openDemotions(r.ctx, topo)
	if err != nil || len(open) != 1 {
		t.Fatalf("%v %v", open, err)
	}
	var ref source.PartitionRef
	for ref = range open[0].parts {
		break
	}
	second := r.pendingJob(away, ref)
	ledByAway(topo, ref, away)
	both, err := r.c.openDemotions(r.ctx, topo)
	if err != nil {
		t.Fatal(err)
	}
	held := map[int64]int{}
	for _, d := range both {
		held[d.Job] = d.Held
	}
	if held[second] != 1 || held[first] != 0 {
		t.Errorf("held per job %v, want the latest (%d) alone", held, second)
	}
}

// Finding 10: an old capture or an unreadable journal is said unknown, never 0 nor "no problem".
func TestLeadershipAwayIsUnknownOnAnOldCaptureOrAnUnreadableJournal(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	topo := copyOf(t, r.topology())
	if why := r.c.awayUnknown(topo, nil); why != "" {
		t.Fatalf("fresh capture: %q", why)
	}
	if why := r.c.awayUnknown(topo, errors.New("db")); why != "journal_unreadable" {
		t.Errorf("journal: %q", why)
	}
	topo.At -= 2 * staleAfter.Milliseconds()
	if why := r.c.awayUnknown(topo, nil); why != "capture_old" {
		t.Errorf("old capture: %q", why)
	}
	got := r.c.leadershipIssue(r.ctx, topo)
	// F3a review 2, N12 (expectation changed on purpose): without a demotion in the last known state, an old capture raises no
	// problem here (the collection problem says it); with one, see TestLeadershipIssueUnknownOnlyWhenADemotionWasKnown....
	if len(got) != 0 {
		t.Errorf("issue %+v", got)
	}
}

// Finding 15: the first replica to lay down is in sync on every undo of a reordering, the partitions picked included.
func TestGuardBackChecksTheISROfTheFirstOnAnyUndoOfAReorder(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	topo := copyOf(t, r.topology())
	x := &topo.Topics[0].Partitions[0]
	from := slices.Clone(x.Replicas)
	to := []int32{from[1], from[0]}
	to = append(to, from[2:]...)
	x.Replicas, x.ISR = slices.Clone(to), slices.DeleteFunc(slices.Clone(from), func(b int32) bool { return b == from[0] })
	m := placement.Move{Topic: topo.Topics[0].Name, Partition: x.ID, From: from, To: to}
	for _, c := range []struct {
		name         string
		job          store.MoveJob
		chosen       bool
		replicasNow  []int32
		wantBlockers int
		wantWarn     int
	}{
		// F3a review 2, N7: out of a demotion, the partition not ready is left out and counted, no longer a blocker.
		{"undo of an undo", store.MoveJob{Kind: actUndo}, false, to, 0, 1},
		{"picked, partition changed since", store.MoveJob{Kind: actLeaders}, true, from, 0, 1},
		{"not picked, changed since: skipped by the undo itself", store.MoveJob{Kind: actUndo}, false, from, 0, 0},
	} {
		x.Replicas = c.replicasNow
		p := &prepared{}
		done := []placement.Move{m}
		if err := r.c.guardBack(c.job, topo, &done, false, c.chosen, p); err != nil || len(p.plan.Blockers) != c.wantBlockers || len(p.plan.Warnings) != c.wantWarn {
			t.Errorf("%s: %v %+v", c.name, err, p.plan.Blockers)
		}
	}
}

// Finding 11: the demotions are asked of the database by kind and date, not read among the 500 latest jobs of every kind: a
// demotion under hundreds of other jobs is followed, and a cut of the demotions themselves is said.
func TestOpenDemotionsAreFilteredByKindAndTheCutIsSaid(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	away := r.topology().Brokers[0].ID
	tp := r.topology().Topics[0]
	ref := source.PartitionRef{Topic: tp.Name, Partition: tp.Partitions[0].ID}
	closed := func(id int64) int64 {
		if err := r.c.moves.Store().SetMoveState(r.ctx, id, store.MoveDone, ""); err != nil {
			t.Fatal(err)
		}
		return id
	}
	// A job of elections alone is closed with its end (F3a review 2, N1): this one reordered, and is done.
	rev := slices.Clone(tp.Partitions[0].Replicas)
	slices.Reverse(rev)
	item := store.MoveItem{Topic: ref.Topic, Partition: ref.Partition, Before: rev, After: tp.Partitions[0].Replicas}
	id, err := r.c.moves.Store().CreateMoveJob(r.ctx, store.MoveJob{Cluster: r.c.Cfg.ID, Kind: actLeaders, Request: jsonOf(t, demoteRequest{Away: []int32{away}})}, []store.MoveItem{item})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.c.moves.Store().SetMoveItems(r.ctx, id, []store.MoveItem{item}, store.ItemDone); err != nil {
		t.Fatal(err)
	}
	closed(id)
	for range awayJobsRead + 5 {
		other, err := r.c.moves.Store().CreateMoveJob(r.ctx, store.MoveJob{Cluster: r.c.Cfg.ID, Kind: actMove}, nil)
		if err != nil {
			t.Fatal(err)
		}
		closed(other)
	}
	topo := copyOf(t, r.topology())
	ledByAway(topo, ref, away)
	open, partial, err := r.c.openDemotionsPartial(r.ctx, topo)
	if err != nil || partial || len(open) != 1 || open[0].Job != id {
		t.Fatalf("a demotion under %d jobs of another kind: %+v partial=%v %v", awayJobsRead+5, open, partial, err)
	}
	for range awayJobsRead {
		closed(r.pendingJob(away, ref))
	}
	if _, partial, err := r.c.openDemotionsPartial(r.ctx, topo); err != nil || !partial {
		t.Errorf("a cut of the demotions is not said: partial=%v %v", partial, err)
	}
}
