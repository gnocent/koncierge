package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// storedJob records a job and the state of its items, with no executor behind it.
func (r *rig) storedJob(job store.MoveJob, state, itemState string, items []store.MoveItem) int64 {
	r.t.Helper()
	job.Cluster = "demo"
	st := r.server.Store()
	id, err := st.CreateMoveJob(r.ctx, job, items)
	if err == nil {
		err = st.SetMoveItems(r.ctx, id, items[:1], itemState)
	}
	if err == nil {
		err = st.SetMoveState(r.ctx, id, state, "")
	}
	if err != nil {
		r.t.Fatal(err)
	}
	return id
}

// stillItems are items of partitions as they are: elections, or a reordering laid when after is the order now.
func (r *rig) stillItems(n int, before func([]int32) []int32) (items []store.MoveItem) {
	r.t.Helper()
	for _, tp := range r.topology().Topics {
		for _, p := range tp.Partitions {
			if !tp.Internal && len(items) < n {
				items = append(items, store.MoveItem{Topic: tp.Name, Partition: p.ID, Before: before(p.Replicas), After: p.Replicas})
			}
		}
	}
	return items
}

func (r *rig) work() []operationWork {
	r.t.Helper()
	w, err := r.c.workOf(r.ctx, r.c.coll.Latest().Topology)
	if err != nil {
		r.t.Fatal(err)
	}
	return w
}

func TestWorkShowsAPausedJob(t *testing.T) {
	r := rigWith(t, openCluster)
	r.watched()
	id := r.slowJob(100_000, 2)
	if err := r.c.moves.Pause(r.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	w := r.work()
	if len(w) != 1 || w[0].Job != id || w[0].External || w[0].Of != 1 || w[0].Done != 0 || w[0].ETAState != "paused" || w[0].EndMs != 0 ||
		w[0].Blocked == nil || w[0].Blocked.Since == 0 || w[0].From == 0 {
		t.Fatalf("%+v %+v", w, w[0].Blocked)
	}
}

func TestWorkShowsAnElection(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	r.watched()
	same := func(b []int32) []int32 { return b }
	id := r.storedJob(store.MoveJob{Kind: actLeaders, Created: 1000}, store.MoveRunning, store.ItemDone, r.stillItems(4, same))
	w := r.work()
	if len(w) != 1 || w[0].Job != id || w[0].Kind != actLeaders || w[0].Done != 1 || w[0].Of != 4 || *w[0].Percent != 25 || w[0].Blocked != nil {
		t.Fatalf("%+v", w)
	}
}

func TestWorkShowsLeadersTakenOffWithNoHour(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	r.watched()
	reversed := func(b []int32) []int32 { b = slices.Clone(b); slices.Reverse(b); return b }
	items := r.stillItems(1, reversed)
	away := items[0].Before[0]
	id := r.storedJob(store.MoveJob{Kind: actLeaders, Request: []byte(`{"away":[` + itoa(int64(away)) + `]}`)}, store.MoveDone, store.ItemDone, items)
	w := r.work()
	if len(w) != 1 || w[0].Job != id || !slices.Equal(w[0].Brokers, []int32{away}) || w[0].Ready == nil || *w[0].Ready+*w[0].NotReady != 1 || w[0].EndMs != 0 || w[0].Of != 0 {
		t.Fatalf("%+v", w)
	}
}

func TestWorkOutside(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	r.watched()
	topo := *r.c.coll.Latest().Topology
	topo.Topics = []source.Topic{{Name: "t", Partitions: []source.Partition{
		{ID: 0, Replicas: []int32{1, 2, 3}, Adding: []int32{3}, Removing: []int32{2}},
		{ID: 1, Replicas: []int32{1, 4}, Adding: []int32{4}},
	}}}
	w, err := r.c.workOf(r.ctx, &topo)
	if err != nil || len(w) != 1 || !w[0].External || w[0].Kind != OpReassignment || w[0].Of != 2 || !slices.Equal(w[0].Brokers, []int32{2, 3, 4}) || w[0].From != 0 || w[0].Percent != nil {
		t.Fatalf("%v %+v", err, w)
	}
}

func TestAPausedJobIsWorkInProgress(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	r.watched()
	same := func(b []int32) []int32 { return b }
	id := r.storedJob(store.MoveJob{Kind: actLeaders}, store.MovePaused, store.ItemDone, r.stillItems(4, same))
	ops := r.c.liveOperationsOf(r.ctx, r.c.coll.Latest().Topology)
	op := reassignmentOf(t, ops)
	if op.Job != id || op.Partitions != 0 || op.Done != 1 || op.Of != 4 || *op.Percent != 25 || op.ETAState != "paused" || op.External {
		t.Fatalf("%+v", op)
	}
	// Running with nothing moving is not said.
	if err := r.server.Store().SetMoveState(r.ctx, id, store.MoveRunning, ""); err != nil {
		t.Fatal(err)
	}
	for _, op := range r.c.liveOperationsOf(r.ctx, r.c.coll.Latest().Topology) {
		if op.Kind == OpReassignment {
			t.Fatalf("%+v", op)
		}
	}
}
