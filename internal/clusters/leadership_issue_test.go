package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// No demotion open, or one that holds no leader any more: nothing. A leader that goes back to the broker set aside: one problem
// whose object is the job, with the leaders held; its remedies are an election for the cluster and a return of that job.
func TestLeadershipIssueSaysTheLeadersStillHeld(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	if got := r.c.leadershipIssue(r.ctx, r.topology()); len(got) != 0 {
		t.Fatalf("without a demotion: %+v", got)
	}
	away := r.topology().Brokers[0].ID
	id := r.startJob(actionBody{Kind: actLeaders, Away: []int32{away}})
	r.finish(id)
	r.c.coll.CollectTopology(r.ctx)
	topo := copyOf(t, r.topology())
	if got := r.c.leadershipIssue(r.ctx, topo); len(got) != 0 {
		t.Fatalf("a demotion done that holds nothing: %+v", got)
	}
	// F3a review 3, 7: failures that no away broker leads any more raise no problem (it lifts on the leaders held, not on a count).
	items, err := r.server.Store().MoveItems(r.ctx, id, "", 1, 0)
	if err != nil || len(items) != 1 {
		t.Fatalf("%v %v", items, err)
	}
	if err := r.server.Store().SetMoveItems(r.ctx, id, items, store.ItemFailed); err != nil {
		t.Fatal(err)
	}
	if got := r.c.leadershipIssue(r.ctx, topo); len(got) != 0 {
		t.Fatalf("failures that hold no leader: %+v", got)
	}
	if err := r.server.Store().SetMoveItems(r.ctx, id, items, store.ItemDone); err != nil {
		t.Fatal(err)
	}
	open, err := r.c.openDemotions(r.ctx, topo)
	if err != nil || len(open) != 1 {
		t.Fatalf("%v %v", open, err)
	}
	var led source.PartitionRef
	for ref := range open[0].parts {
		led = ref
		break
	}
	for ti := range topo.Topics {
		for pi := range topo.Topics[ti].Partitions {
			if x := &topo.Topics[ti].Partitions[pi]; (source.PartitionRef{Topic: topo.Topics[ti].Name, Partition: x.ID}) == led {
				x.Leader = away
			}
		}
	}
	got := r.c.leadershipIssue(r.ctx, topo)
	if len(got) != 1 || got[0].Kind != diag.KindLeadershipAway || got[0].Severity != diag.Info || got[0].Counts.Partitions != 1 ||
		len(got[0].Items) != 1 || got[0].Items[0].Value != 1 || !slices.Equal(got[0].Focus.Brokers, []int32{away}) {
		t.Fatalf("%+v", got)
	}
	// The remedies: one election for the cluster, one return per demotion (the job).
	fi := FleetIssue{Issue: got[0], Class: ClassProblem}
	rem := buildRemedies([]FleetIssue{fi}, diag.Input{Topology: topo}, 0, "")[0]
	if e := remedEntry(rem, "leadership_away.elect"); e == nil || len(e.Gestures) != 1 || e.Gestures[0].Body.Kind != actLeaders || !slices.Equal(e.Gestures[0].Body.Away, []int32{away}) {
		t.Errorf("elect: %+v", e)
	}
	if e := remedEntry(rem, "leadership_away.back"); e == nil || len(e.Gestures) != 1 || e.Gestures[0].Body.Kind != actUndo || e.Gestures[0].Body.Job != id || e.Gestures[0].Item != got[0].Items[0].Name {
		t.Errorf("back: %+v", e)
	}
}
