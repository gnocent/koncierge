package clusters

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/placement"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// tight criteria make a rebalance move much on a small cluster.
var tight = []placement.Criterion{{Name: placement.ByDisk, Tolerance: 0.01}, {Name: placement.ByReplicas, Tolerance: 0.01}}

func userTopics(topo *source.Topology) []string {
	var out []string
	for _, tp := range topo.Topics {
		if !tp.Internal {
			out = append(out, tp.Name)
		}
	}
	return out
}

func (r *rig) planWithin(body actionBody) (planIn, placementView) {
	r.t.Helper()
	p := r.plan(body)
	return p, p.view(r.t)
}

func (r *rig) statusOf(body actionBody) int {
	r.t.Helper()
	status, _ := r.post("/api/v1/clusters/demo/actions/plan", body)
	return status
}

func TestAScopeMovesOnlyItsPartitionsAndJudgesOnTheWholeCluster(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	topo := r.topology()
	names := userTopics(topo)
	_, whole := r.planWithin(actionBody{Kind: actRebalance, Criteria: tight})
	if whole.Partitions < 4 {
		t.Skipf("the simulated cluster moves %d partitions at most: no scope to tell", whole.Partitions)
	}
	var topics []string
	if whole.Partitions < 1 {
		t.Skip("nothing moves")
	}
	for _, m := range whole.Moves {
		if !slices.Contains(topics, m.Topic) && slices.Contains(names, m.Topic) {
			topics = append(topics, m.Topic)
		}
	}
	if len(topics) == 0 {
		t.Skip("only an internal topic moves")
	}
	body := actionBody{Kind: actRebalance, Criteria: tight, Within: &placementScope{Topics: topics[:1]}}
	p, v := r.planWithin(body)
	if p.blockedBy("no_change") {
		t.Skipf("the topic %s does not move alone", topics[0])
	}
	if p.Target != "topics:1" || v.Scope == nil || v.Scope.Kind != "topics" || v.Scope.TopicCount != 1 || v.Scope.ClusterPartitions <= v.Scope.Partitions {
		t.Fatalf("target %q scope %+v", p.Target, v.Scope)
	}
	for _, m := range v.Moves {
		if m.Topic != topics[0] {
			t.Errorf("a partition of %s moves: %+v", m.Topic, m)
		}
	}
	// The disks of the preview are those of the cluster whole.
	var disks int64
	for _, b := range v.Brokers {
		disks += b.Bytes
	}
	if disks != v.Scope.ClusterBytes {
		t.Errorf("the brokers hold %d, the cluster %d", disks, v.Scope.ClusterBytes)
	}
	if v.Scope.Bytes >= v.Scope.ClusterBytes {
		t.Errorf("the part is the whole: %+v", v.Scope)
	}
	// Replayed with its fingerprint, it is the plan seen.
	id := r.startJob(body)
	j, err := r.server.Store().MoveJobByID(r.ctx, "demo", id)
	if err != nil || j.Counts[store.ItemPending]+j.Counts[store.ItemMoving] != v.Partitions || j.Target != "topics:1" || len(j.Request) == 0 {
		t.Errorf("job %+v %v for %d partitions", j, err, v.Partitions)
	}
}

// A reassignment that someone else started, on a topic outside the scope, blocks it still: the throttle is the cluster's.
func TestAReassignmentOutsideTheScopeStillBlocks(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	topo := r.topology()
	names := userTopics(topo)
	outside := topo.Topic(names[len(names)-1])
	x := outside.Partitions[0]
	var spare int32 = -1
	for _, b := range topo.Brokers {
		if !slices.Contains(x.Replicas, b.ID) {
			spare = b.ID
		}
	}
	to := slices.Clone(x.Replicas)
	to[len(to)-1] = spare
	if err := r.sim.Reassign(outside.Name, x.ID, to); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectTopology(r.ctx)
	p, _ := r.planWithin(actionBody{Kind: actRebalance, Criteria: tight, Within: &placementScope{Topics: names[:1]}})
	if !p.blockedBy("partitions_moving") {
		t.Errorf("blockers %+v", p.Blockers)
	}
}

func TestABrokerAvoidedReceivesNothing(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	_, whole := r.planWithin(actionBody{Kind: actRebalance, Criteria: tight})
	if whole.Partitions == 0 {
		t.Skip("nothing moves")
	}
	got := map[int32]int{}
	for _, m := range whole.Moves {
		for _, id := range m.To {
			if !slices.Contains(m.From, id) {
				got[id]++
			}
		}
	}
	var busiest int32
	for id, n := range got {
		if n > got[busiest] {
			busiest = id
		}
	}
	_, v := r.planWithin(actionBody{Kind: actRebalance, Criteria: tight, Avoid: []int32{busiest}})
	for _, m := range v.Moves {
		if slices.Contains(m.To, busiest) && !slices.Contains(m.From, busiest) {
			t.Errorf("the broker %d avoided receives %+v", busiest, m)
		}
	}
	if !slices.Equal(v.Avoid, []int32{busiest}) {
		t.Errorf("the preview does not say it: %v", v.Avoid)
	}
}

func TestTheInternalTopicsAreLeftOutByDefault(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	var internal string
	for _, tp := range r.topology().Topics {
		if tp.Internal {
			internal = tp.Name
		}
	}
	if internal == "" {
		t.Skip("the simulated cluster has no internal topic")
	}
	p, v := r.planWithin(actionBody{Kind: actRebalance, Criteria: tight, Within: &placementScope{Topics: []string{internal}}})
	if !p.blockedBy("no_change") || v.Scope == nil || v.Scope.TopicCount != 0 {
		t.Errorf("left out: blockers %+v scope %+v", p.Blockers, v.Scope)
	}
	_, v = r.planWithin(actionBody{Kind: actRebalance, Criteria: tight, Within: &placementScope{Topics: []string{internal}, Internal: true}})
	if v.Scope == nil || v.Scope.TopicCount != 1 || !v.Scope.Internal || len(v.Scope.InternalLeft) != 0 {
		t.Errorf("taken in: %+v", v.Scope)
	}
}

// The preview names the topics the part really holds: an internal topic that was named and left out is said apart, not copied
// into the list that the approver reads.
func TestTheScopeOfTopicsNamesOnlyTheTopicsKept(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	topo := r.topology()
	var internal string
	for _, tp := range topo.Topics {
		if tp.Internal {
			internal = tp.Name
		}
	}
	if internal == "" {
		t.Skip("the simulated cluster has no internal topic")
	}
	names := userTopics(topo)
	if len(names) < 2 {
		t.Skip("fewer than two topics")
	}
	named := []string{names[1], internal, names[0]}
	_, v := r.planWithin(actionBody{Kind: actRebalance, Criteria: tight, Within: &placementScope{Topics: named}})
	if v.Scope == nil || v.Scope.TopicCount != 2 || len(v.Scope.Topics) != 2 || v.Scope.Topics[0] != min(names[0], names[1]) || len(v.Scope.InternalLeft) != 1 || v.Scope.InternalLeft[0] != internal {
		t.Errorf("scope: %+v", v.Scope)
	}
	for _, n := range v.Scope.Topics {
		if n == internal {
			t.Errorf("the internal topic left out is listed with the others: %v", v.Scope.Topics)
		}
	}
}

func TestScopeIsRefusedWhereItDoesNotBelongOrIllFormed(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	names := userTopics(r.topology())
	many := make([]string, maxScopeTopics+1)
	for i := range many {
		many[i] = fmt.Sprint("t", i)
	}
	drain := int32(1)
	for name, body := range map[string]actionBody{
		"a scope on a drain":     {Kind: actDrain, Broker: &drain, Within: &placementScope{Topics: names[:1]}},
		"avoid on a drain":       {Kind: actDrain, Broker: &drain, Avoid: []int32{2}},
		"an unknown family":      {Kind: actRebalance, Within: &placementScope{Family: "no-such-family"}},
		"an unknown team":        {Kind: actRebalance, Within: &placementScope{Team: "no-such-team"}},
		"an unknown topic":       {Kind: actRebalance, Within: &placementScope{Topics: []string{"no-such-topic"}}},
		"a family and a team":    {Kind: actRebalance, Within: &placementScope{Family: "a", Team: "b"}},
		"nothing named":          {Kind: actRebalance, Within: &placementScope{Internal: true}},
		"too many topics":        {Kind: actRebalance, Within: &placementScope{Topics: many}},
		"a topic twice":          {Kind: actRebalance, Within: &placementScope{Topics: []string{names[0], names[0]}}},
		"an unknown broker":      {Kind: actRebalance, Avoid: []int32{9999}},
		"a broker avoided twice": {Kind: actRebalance, Avoid: []int32{1, 1}},
	} {
		if status := r.statusOf(body); status != 400 {
			t.Errorf("%s: %d", name, status)
		}
	}
}

func TestRequestOfARebalanceIsKept(t *testing.T) {
	b := actionBody{Kind: actRebalance, Criteria: tight, Avoid: []int32{3}, Within: &placementScope{Family: "orders"}, CapCPU: 0.7}
	got := string(requestOf(b, 5))
	for _, want := range []string{`"within":{"family":"orders"}`, `"avoid":[3]`, `"cap_cpu":0.7`, `"rate":5`, `"criteria"`} {
		if !strings.Contains(got, want) {
			t.Errorf("%s lacks %s", got, want)
		}
	}
	if requestOf(actionBody{Kind: actMove}, 5) != nil {
		t.Errorf("a move keeps no request")
	}
}
