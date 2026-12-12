package clusters

import (
	"testing"

	"koncierge/internal/store"
)

// F3a review 2, N14: the table of the partitions is built only when a job with away exists; a job of leaders without away builds none.
func TestOpenDemotionsBuildsNoTableForAJobWithoutAway(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	// A job of leaders without away (an equalising): started as the journal keeps it, with an election alone as its item.
	x := r.topology().Topics[0].Partitions[0]
	item := store.MoveItem{Topic: r.topology().Topics[0].Name, Partition: x.ID, Before: x.Replicas, After: x.Replicas}
	if _, err := r.c.moves.Start(r.ctx, store.MoveJob{Kind: actLeaders, Target: r.c.Cfg.ID, Actor: "alice"}, []store.MoveItem{item}, r.topology()); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectTopology(r.ctx)
	before := awayTables.Load()
	if _, err := r.c.openDemotions(r.ctx, r.topology()); err != nil {
		t.Fatal(err)
	}
	if n := awayTables.Load() - before; n != 0 {
		t.Errorf("%d tables of the partitions built for a job without away", n)
	}
}
