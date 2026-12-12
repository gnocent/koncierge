package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/diag"
)

// A failed connector touches a root by the topics the collection holds, and without a root nothing is computed.
func TestCorrelateLinksAConnectorByTheTopicsOfTheCollection(t *testing.T) {
	r := connectSimRig(t)
	r.c.ReadConnectNow(r.ctx)
	topo := r.c.coll.Latest().Topology
	topics := r.c.connectorTopics()["main/audit-sink"]
	if topo == nil || len(topics) == 0 || topo.Topic(topics[0]) == nil || len(topo.Topic(topics[0]).Partitions[0].Replicas) == 0 {
		t.Fatalf("no topic known for the connector: %v", topics)
	}
	root := diag.Issue{ID: "broker_lost:9", Kind: diag.KindBrokerLost, Focus: diag.Focus{Brokers: []int32{topo.Topic(topics[0]).Partitions[0].Replicas[0]}}}
	in := diag.Input{Topology: topo}
	var failed diag.Issue
	for _, is := range r.c.connectIssues() {
		if is.Subject == "main/audit-sink" {
			failed = is
		}
	}
	if failed.ID == "" {
		t.Fatal("the connector does not fail")
	}
	items := []diag.Issue{root, failed}
	r.c.correlate(in, items)
	if l := items[1].Link; l == nil || l.Root != root.ID || !l.All() || !slices.Equal(items[1].Objects, []string{"main/audit-sink"}) {
		t.Errorf("%+v", items[1].Link)
	}
	alone := []diag.Issue{failed}
	r.c.correlate(in, alone)
	if alone[0].Link != nil || len(alone[0].Objects) != 0 {
		t.Errorf("without a root nothing is computed: %+v", alone[0])
	}
}
