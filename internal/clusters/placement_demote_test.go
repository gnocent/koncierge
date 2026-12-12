package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

func hasNote(notes []note, code string) bool {
	return slices.ContainsFunc(notes, func(n note) bool { return n.Code == code })
}

// A demotion previews what it reorders and elects, tells the coordinators and transactions as information only, and an
// unknown broker is a blocker, not a partition left.
func TestDemotePlanCountsAndTellsOnlyInformation(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	topo := r.topology()
	away := topo.Brokers[0].ID
	want := 0
	for _, tp := range topo.Topics {
		for _, x := range tp.Partitions {
			if len(x.Replicas) > 0 && (x.Replicas[0] == away || x.Leader == away) {
				want++
			}
		}
	}
	p := r.plan(actionBody{Kind: actLeaders, Away: []int32{away}})
	v := p.view(t)
	if len(p.Blockers) != 0 {
		t.Fatalf("blockers: %+v", p.Blockers)
	}
	if v.Partitions+v.Elected > want || v.Partitions == 0 {
		t.Errorf("the plan takes %d+%d partitions, the broker holds %d", v.Partitions, v.Elected, want)
	}
	for _, code := range []string{"demote_coordinators", "demote_transactions", "demote_topic_created_later"} {
		if !hasNote(p.Warnings, code) {
			t.Errorf("%s is not told: %+v", code, p.Warnings)
		}
	}
	if q := r.plan(actionBody{Kind: actLeaders, Away: []int32{9999}}); !hasNote(q.Blockers, "away_broker_unknown") {
		t.Errorf("an unknown broker is not a blocker: %+v", q.Blockers)
	}
}

// The job of a demotion leaves no leader to the broker, and keeps what it asked.
func TestDemoteRunTakesTheLeadersAway(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	away := r.topology().Brokers[0].ID
	id := r.startJob(actionBody{Kind: actLeaders, Away: []int32{away}})
	j := r.finish(id)
	if j.State != store.MoveDone || j.Kind != actLeaders || string(j.Request) == "" {
		t.Fatalf("%+v", j)
	}
	for _, tp := range r.topology().Topics {
		for _, x := range tp.Partitions {
			if len(x.Replicas) > 1 && (x.Replicas[0] == away || x.Leader == away) {
				t.Errorf("%s/%d is still led from %d: %v leader %d", tp.Name, x.ID, away, x.Replicas, x.Leader)
			}
		}
	}
}

// The notes about the coordinators are told only for brokers that lead some: the partitions of the group and of the transaction
// coordinators they lead are counted, the others' not.
func TestCoordinatorsLedByCountsOnlyTheBrokersAway(t *testing.T) {
	part := func(leader int32) source.Partition { return source.Partition{Leader: leader} }
	topo := &source.Topology{Topics: []source.Topic{
		{Name: "__consumer_offsets", Partitions: []source.Partition{part(1), part(1), part(2)}},
		{Name: "__transaction_state", Partitions: []source.Partition{part(2)}},
		{Name: "orders", Partitions: []source.Partition{part(1)}},
	}}
	if g, x := coordinatorsLedBy(topo, []int32{1}); g != 2 || x != 0 {
		t.Errorf("broker 1: %d groups, %d transactions", g, x)
	}
	if g, x := coordinatorsLedBy(topo, []int32{3}); g != 0 || x != 0 {
		t.Errorf("broker 3 leads none: %d, %d", g, x)
	}
}
