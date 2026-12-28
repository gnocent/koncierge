package clusters

import (
	"encoding/json"
	"testing"

	connectfake "koncierge/internal/connect/fake"
	"koncierge/internal/security"
)

// An unchanged cluster gives the same plan twice for every kind of gesture, so planMoved must never say that it moved;
// and another plan is told for each of them.
func TestPlanMovedKindByKind(t *testing.T) {
	r := newApprovalRigOf(t, "")
	one := int32(1)
	retention := "1000"
	acl := aclOf(security.Topic, security.Literal, "orders", "User:p", security.Read, security.Allow)
	task := 0
	bodies := []actionBody{
		{Kind: actTopicCreate, Topic: "fresh", Partitions: 1, Replication: 1},
		{Kind: actTopicConfig, Topic: "orders", Config: map[string]*string{"retention.ms": &retention}},
		{Kind: actTopicPartitions, Topic: "orders", Partitions: 24},
		deleteOrders,
		{Kind: actTopicPurge, Topic: "orders", To: "keep:1"},
		{Kind: actTopicCopy, Source: "orders", Topic: "orders-again"},
		{Kind: actOffsetsReset, Group: "analytics", To: "latest"},
		{Kind: actOffsetsAlign, Groups: []string{"billing"}, Source: "analytics", Topics: []string{"orders"}},
		{Kind: actOffsetsDelete, Group: "analytics", Topics: []string{"orders"}},
		{Kind: actOffsetsClean, Topics: []string{"orders"}, Keep: "billing"},
		{Kind: actOffsetsSkip, Group: "analytics", To: "shift:+1", Parts: []topicParts{{Topic: "orders", Partitions: []int32{0}}}},
		{Kind: actOffsetsTransfer, Group: "billing", Source: "analytics", Topic: "orders", Force: true},
		{Kind: actGroupDelete, Group: "analytics"},
		{Kind: actMove, Topic: "orders", From: []int32{1}, Brokers: []int32{2, 3}},
		{Kind: actDrain, Broker: &one},
		{Kind: actReplication, Topic: "orders", Replication: 1},
		{Kind: actLeaders},
		{Kind: actRebalance},
		{Kind: actSCRAMUpsert, User: "p", Mechanism: "SCRAM-SHA-256", Iterations: 4096},
		{Kind: actSCRAMDelete, User: "p", Mechanism: "SCRAM-SHA-256"},
		{Kind: actACLCreate, ACLs: []security.ACL{acl}},
		{Kind: actACLDelete, ACLs: []security.ACL{acl}},
		{Kind: actQuotaSet, Entity: []security.QuotaEntity{qUser("p")}, Limits: map[string]float64{"producer_byte_rate": 1}},
		{Kind: actQuotaDelete, Entity: []security.QuotaEntity{qUser("p")}},
	}
	connectors := []actionBody{
		{Kind: actConnectorPause, Connect: "main", Connector: "orders-source"},
		{Kind: actConnectorResume, Connect: "main", Connector: "orders-source"},
		{Kind: actConnectorStop, Connect: "main", Connector: "orders-source"},
		{Kind: actConnectorRestart, Connect: "main", Connector: "orders-source"},
		{Kind: actTaskRestart, Connect: "main", Connector: "audit-sink", Task: &task},
		{Kind: actConnectorDelete, Connect: "main", Connector: "orders-source"},
		{Kind: actConnectorOffsets, Connect: "main", Connector: "orders-source", ResetOffsets: true},
		{Kind: actConnectorBulk, Connect: "main", Op: "pause", Connectors: []string{"orders-source"}},
		{Kind: actConnectorLog, Connect: "main", Logger: "org.apache.kafka", LogLevel: "DEBUG", Minutes: 5},
	}
	k := newConnectApprovalRig(t, connectfake.Demo())
	k.mustCluster("k").readConnects(t.Context(), true)
	planned := 0
	check := func(r *approvalRig, cluster string, body actionBody) {
		plan := func() (json.RawMessage, *planOut) {
			status, out := r.alice.do("POST", "/api/v1/clusters/"+cluster+"/actions/plan", body)
			if status != 200 {
				t.Logf("%s: %d %s", body.Kind, status, out)
				return nil, nil
			}
			p := &planOut{}
			if err := json.Unmarshal([]byte(out), p); err != nil {
				t.Fatal(err)
			}
			return json.RawMessage(out), p
		}
		kept, first := plan()
		_, again := plan()
		if first == nil || again == nil {
			t.Errorf("%s: not planned", body.Kind)
			return
		}
		planned++
		if got := planMoved(body.Kind, kept, &previewNow{planOut: again}); got == nil || *got {
			t.Errorf("%s, unchanged: %v (%s)", body.Kind, got, kept)
		}
		again.ChangesTotal++
		if got := planMoved(body.Kind, kept, &previewNow{planOut: again}); got == nil || !*got {
			t.Errorf("%s, changed: %v", body.Kind, got)
		}
	}
	for _, body := range bodies {
		check(r, "b", body)
	}
	for _, body := range connectors {
		check(k, "k", body)
	}
	t.Logf("%d kinds planned", planned)
}
