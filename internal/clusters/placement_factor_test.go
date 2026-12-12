package clusters

import (
	"fmt"
	"slices"
	"testing"

	"koncierge/internal/store"
)

// An undo of an undo of a drain, or of a retry, asks for its own number as the drain does.
func TestTheUndoOfAnUndoOfADrainAsksForItsNumber(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	broker := r.topology().Brokers[0].ID
	drain := r.finish(r.startJob(actionBody{Kind: actDrain, Broker: &broker})).ID
	back := r.finish(r.startJob(actionBody{Kind: actUndo, Job: drain}))
	if back.State != store.MoveDone {
		t.Fatalf("%+v", back)
	}
	if p := r.plan(actionBody{Kind: actUndo, Job: back.ID}); !p.Destructive || p.Confirm != fmt.Sprint(back.ID) {
		t.Errorf("the undo of an undo of a drain asks for nothing: %+v", p)
	}
}

// A job that is not of replication and holds a resizing move is refused by the preview of its undo.
func TestAnUndoThatChangesTheFactorIsBlockedUnlessItComesFromAReplication(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	tp := r.topology().Topics[0]
	x := tp.Partitions[0]
	var extra int32
	for _, b := range r.topology().Brokers {
		if !slices.Contains(x.Replicas, b.ID) {
			extra = b.ID
		}
	}
	grown := append(slices.Clone(x.Replicas), extra)
	st := r.server.Store()
	id, err := st.CreateMoveJob(r.ctx, store.MoveJob{Cluster: "demo", Kind: actMove, Target: tp.Name, Actor: "alice", Rate: 1 << 20},
		[]store.MoveItem{{Topic: tp.Name, Partition: x.ID, Before: grown, After: x.Replicas, Bytes: 1}})
	if err != nil {
		t.Fatal(err)
	}
	items, _ := st.MoveItems(r.ctx, id, "", 10, 0)
	if err := st.SetMoveItems(r.ctx, id, items, store.ItemDone); err != nil {
		t.Fatal(err)
	}
	if err := st.SetMoveState(r.ctx, id, store.MoveDone, ""); err != nil {
		t.Fatal(err)
	}
	if p := r.plan(actionBody{Kind: actUndo, Job: id}); !p.blockedBy("rf_change") {
		t.Errorf("%+v", p.Blockers)
	}
}
