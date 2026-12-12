package clusters

import (
	"testing"
)

// F3a review 2, N12: an old capture alone raises nothing (the collection problem says it); it raises "unknown" only when the last
// state known had a demotion, or when the journal cannot be read.
func TestLeadershipIssueUnknownOnlyWhenADemotionWasKnownOrTheJournalIsUnreadable(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	old := copyOf(t, r.topology())
	old.At -= 2 * staleAfter.Milliseconds()
	if got := r.c.leadershipIssue(r.ctx, old); len(got) != 0 {
		t.Fatalf("an old capture of a cluster without a demotion raises %+v", got)
	}
	r.startJob(actionBody{Kind: actLeaders, Away: []int32{r.topology().Brokers[0].ID}})
	if got := r.c.leadershipIssue(r.ctx, old); len(got) != 1 || got[0].Subject != "unknown" {
		t.Fatalf("an old capture with a demotion open does not say unknown: %+v", got)
	}
	r.server.Store().Close()
	if got := r.c.leadershipIssue(r.ctx, r.topology()); len(got) != 1 || got[0].Subject != "unknown" {
		t.Errorf("an unreadable journal does not say unknown: %+v", got)
	}
}
