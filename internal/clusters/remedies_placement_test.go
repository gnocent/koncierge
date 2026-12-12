package clusters

import (
	"fmt"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

func TestRemedPlacementGestures(t *testing.T) {
	topo := &source.Topology{
		Brokers: []source.Broker{{ID: 1}, {ID: 2}},
		Topics: []source.Topic{
			{Name: "once", Partitions: []source.Partition{{ID: 0, Replicas: []int32{1}}}},
			{Name: "twice", Partitions: []source.Partition{{ID: 0, Replicas: []int32{1, 2}}}},
		},
	}
	in := diag.Input{Topology: topo}
	// One election of the preferred leaders for the whole problem.
	e := remedEntry(remedyOf(t, ClassProblem, diag.KindLeadersNotPreferred, in, diag.Item{Name: "1"}, diag.Item{Name: "2"}), "leaders_not_preferred.elect")
	if len(e.Gestures) != 1 || e.Gestures[0].Body.Kind != "placement.leaders" || e.Gestures[0].Body.Topic != "" {
		t.Errorf("%+v", e)
	}
	// Copies: min(3, brokers) = 2 here; a topic that has them is left out.
	r := remedyOf(t, ClassProblem, diag.KindExposedBroker, in, diag.Item{Name: "once"}, diag.Item{Name: "twice"})
	e = remedEntry(r, "exposed_broker.replication")
	if len(e.Gestures) != 1 || e.Gestures[0].Item != "once" || e.Gestures[0].Body.Replication != 2 {
		t.Errorf("%+v", e.Gestures)
	}
	// A rebalance of the topics of the problem only.
	e = remedEntry(remedyOf(t, ClassProblem, diag.KindExposedRack, in, diag.Item{Name: "once"}, diag.Item{Name: "twice"}), "exposed_rack.rebalance")
	if len(e.Gestures) != 1 || len(e.Gestures[0].Body.Within.Topics) != 2 {
		t.Errorf("%+v", e.Gestures)
	}
}

func TestRemedCollectionPartialOnlyForARefusedRight(t *testing.T) {
	build := func(principal string, texts ...string) *RemedyEntry {
		var items []diag.Item
		for _, x := range texts {
			items = append(items, diag.Item{Name: x})
		}
		is := FleetIssue{Issue: diag.Issue{ID: diag.KindCollectionPartial, Kind: diag.KindCollectionPartial, Items: items, Total: len(items)}, Class: ClassProblem}
		return remedEntry(buildRemedies([]FleetIssue{is}, diag.Input{Topology: &source.Topology{}}, 0, principal)[0], "collection_partial.acl")
	}
	e := build("User:koncierge", "broker configs: 2 refused: CLUSTER_AUTHORIZATION_FAILED: Cluster authorization failed.")
	if e == nil || len(e.Gestures) != 1 {
		t.Fatalf("%+v", e)
	}
	a := e.Gestures[0].Body.ACLs[0]
	if e.Gestures[0].Body.Kind != "acl.create" || a.Principal != "User:koncierge" || a.Operation != "DescribeConfigs" || a.Name != "kafka-cluster" {
		t.Errorf("%+v", a)
	}
	// The groups: listing, describing, commits ask Describe on the group.
	for _, x := range []string{"groups: GROUP_AUTHORIZATION_FAILED: Not authorized", "members: 2 refused: not authorized", "commits: 3 groups: GROUP_AUTHORIZATION_FAILED: Group authorization failed."} {
		if e := build("User:koncierge", x); e == nil || len(e.Gestures) != 1 || e.Gestures[0].Body.ACLs[0].ResourceType != "group" || e.Gestures[0].Body.ACLs[0].Operation != "Describe" {
			t.Errorf("%s: %+v", x, e)
		}
	}
	// A lapsed certificate, a lost connection, an account that cannot be told: no gesture.
	if build("User:koncierge", "metadata: x509: certificate has expired") != nil || build("", "broker configs: not authorized") != nil {
		t.Error("a gesture where no right was refused")
	}
}

func TestRemedExposedTopicsAreNotCutAtFifty(t *testing.T) {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1}, {ID: 2}}}
	for i := range 60 {
		topo.Topics = append(topo.Topics, source.Topic{Name: fmt.Sprintf("t%02d", i), Partitions: []source.Partition{{ID: 0, Replicas: []int32{1}}}})
	}
	if got := diag.ExposedTopics(diag.Input{Topology: topo}, diag.KindExposedBroker); len(got) != 60 {
		t.Errorf("%d topics", len(got))
	}
}
