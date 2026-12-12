package clusters

import (
	"strconv"
	"testing"

	"koncierge/internal/source"
)

// F3a review 2, N13: an election with nothing to do at the execution (the first replica leads already) is left and counted, not sent.
func TestDemoteRunLeavesTheElectionWhoseFirstReplicaLeadsAlready(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	away := r.topology().Brokers[0].ID
	electionsOnly(r, away)
	body := actionBody{Kind: actLeaders, Away: []int32{away}}
	seen := r.plan(body)
	v := seen.view(t)
	if v.Elected == 0 || len(v.Elections) == 0 {
		t.Fatal("no election in the plan seen")
	}
	e := v.Elections[0]
	topo := copyOf(t, r.topology())
	for i := range topo.Topics {
		for j := range topo.Topics[i].Partitions {
			if x := &topo.Topics[i].Partitions[j]; topo.Topics[i].Name == e.Topic && x.ID == e.Partition {
				x.Leader = x.Replicas[0]
			}
		}
	}
	_ = source.PartitionRef{}
	now, p := replanSeen(t, r, body, seen, topo)
	if now.Elected != v.Elected-1 {
		t.Errorf("seen %d elections, run %d: the one that leads already is sent", v.Elected, now.Elected)
	}
	before := 0
	for _, n := range seen.Warnings {
		if n.Code == "demote_left" {
			before, _ = strconv.Atoi(n.Detail)
		}
	}
	if want := strconv.Itoa(before + 1); noteDetail(p.plan.Warnings, "demote_left") != want {
		t.Errorf("the election left is not counted: %+v", p.plan.Warnings)
	}
}
