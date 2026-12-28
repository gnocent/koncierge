package clusters

import (
	"encoding/json"
	"math"
	"testing"
)

// A rebalance that ends says, beside each spread, the one the cluster had before: the one its plan showed.
func TestSummaryBefore(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	was := rebalanceLimit
	t.Cleanup(func() { rebalanceLimit = was })
	rebalanceLimit = 1
	body := actionBody{Kind: actRebalance, Criteria: tight}
	p := r.plan(body)
	if p.blockedBy("no_change") {
		t.Skip("the simulated cluster is balanced")
	}
	var planned struct {
		Criteria []criterionSpread `json:"criteria"`
	}
	if err := json.Unmarshal(p.After, &planned); err != nil {
		t.Fatal(err)
	}
	id := r.startJob(body)
	r.c.moves.SetRate(r.ctx, "alice", id, 1<<30)
	r.finish(id)
	r.c.coll.CollectTopology(r.ctx)
	s := r.summaryOf(id)
	if s == nil || len(s.Criteria) != len(planned.Criteria) {
		t.Fatalf("summary: %+v, plan %+v", s, planned)
	}
	for i, c := range s.Criteria {
		if !c.Before.ok || math.Abs(c.Before.v-planned.Criteria[i].Before) > 0.5 {
			t.Errorf("%s: before %+v, the plan said %v", c.Name, c.Before, planned.Criteria[i].Before)
		}
	}
}
