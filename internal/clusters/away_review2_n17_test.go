package clusters

import (
	"slices"
	"testing"
)

// F3a review 2, N17: a demotion B opened between the preview and the execution of A holds a broker away: the reordering of A that
// would put that broker first is left and counted, never run.
func TestDemoteRunLeavesTheOrderThatPutsFirstABrokerAnOpenDemotionHolds(t *testing.T) {
	r := rigWith(t, openCluster)
	body, seen, _ := demoteSeen(r)
	v := seen.view(t)
	if len(v.Moves) == 0 {
		t.Fatal("no reordering in the plan seen")
	}
	y := v.Moves[0].To[0]
	// The plan kept is one for the cluster: the preview of B overwrites it, so that of A is kept again as it was seen.
	pre, err := planDemote(r.ctx, r.c, r.topology(), body)
	if err != nil {
		t.Fatal(err)
	}
	r.startJob(actionBody{Kind: actLeaders, Away: []int32{y}})
	pre.keep(seen.Fingerprint)
	r.c.coll.CollectTopology(r.ctx)
	now, p := replanSeen(t, r, body, seen, r.topology())
	if now.Partitions >= v.Partitions {
		t.Errorf("seen %d reorderings, run %d: the broker %d held away is still put first", v.Partitions, now.Partitions, y)
	}
	for _, m := range now.Moves {
		if m.To[0] == y {
			t.Errorf("%s/%d puts first the broker %d that an open demotion holds", m.Topic, m.Partition, y)
		}
	}
	if !slices.ContainsFunc(p.plan.Warnings, func(n note) bool { return n.Code == "demote_left" }) {
		t.Errorf("the orders left are not counted: %+v", p.plan.Warnings)
	}
}
