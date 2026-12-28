package clusters

import (
	"testing"

	"koncierge/internal/source"
)

// A subject tells which topics use it by their names, who writes and who reads them, and which schemas refer to it; it asks nothing of the
// registry once it was read.
func TestTheUsageOfASubject(t *testing.T) {
	r := schemasRig(t)
	var u usageOut
	if status := r.get("/api/v1/clusters/demo/schemas/orders-value/usage", &u); status != 200 {
		t.Fatalf("usage: %d", status)
	}
	if len(u.Topics) != 1 || u.Topics[0].Name != "orders" || u.Topics[0].Role != "value" || u.Topics[0].Match != matchTopicName || u.NoTopic != "" || u.At == 0 {
		t.Fatalf("topics: %+v", u)
	}
	var orders struct {
		Summary topicOut `json:"summary"`
	}
	r.get("/api/v1/clusters/demo/topics/orders", &orders)
	if want, got := orders.Summary.MeanSize, u.Topics[0].MeanSize; want == nil || got == nil || *got != *want {
		t.Errorf("the size of its messages: %v, the page of the topic has %v", got, want)
	}
	if len(u.Topics[0].Readers) == 0 {
		t.Errorf("no group reads orders: %+v", u.Topics[0])
	}
	var money usageOut
	r.get("/api/v1/clusters/demo/schemas/common-money/usage", &money)
	if len(money.ReferencedBy) != 1 || money.ReferencedBy[0].Subject != "payments-value" || money.ReferencedBy[0].Name != "common/money.proto" || money.ReferencesScope != "latest" {
		t.Errorf("referenced by: %+v", money.ReferencedBy)
	}
	if money.NoTopic != noTopicRecordName || len(money.Topics) != 0 {
		t.Errorf("a subject with no topic: %+v", money)
	}
	var pay usageOut
	r.get("/api/v1/clusters/demo/schemas/payments-value/usage", &pay)
	if len(pay.References) != 1 || pay.References[0].Subject != "common-money" {
		t.Errorf("references: %+v", pay.References)
	}
	if status := r.get("/api/v1/clusters/demo/schemas/nobody/usage", nil); status != 404 {
		t.Errorf("unknown subject: %d", status)
	}
	// the list says how many topics each subject is tied to
	var list schemasOut
	r.get("/api/v1/clusters/demo/schemas", &list)
	for _, it := range list.Items {
		if it.Subject == "orders-value" && (it.Topics == nil || *it.Topics != 1) {
			t.Errorf("topics of orders-value in the list: %v", it.Topics)
		}
		if it.Subject == "common-money" && (it.Topics == nil || *it.Topics != 0) {
			t.Errorf("topics of common-money in the list: %v", it.Topics)
		}
	}
}

// Nothing of the registry or the cluster is asked once they were read: the registry that stops answering still has its usage told.
func TestTheUsageAsksNothingOfTheRegistry(t *testing.T) {
	r, stub := stateRig(t, 3)
	r.c.schemaPass(r.ctx)
	asked := stub.count("")
	if status := r.get("/api/v1/clusters/demo/schemas/s0001-value/usage", nil); status != 200 || stub.count("") != asked {
		t.Errorf("usage: %d, %d requests more", status, stub.count("")-asked)
	}
}

// The video clusters do not resolve the retention: the usage tells it all the same, and nothing for a topic that is only compacted
// or whose configuration did not come.
func TestTheUsageTellsTheRetention(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: video-prod-par1\n    schema_registry: {sim: true, sim_history: true, sim_subjects: 20}\n")
	r.run(2)
	var audit, profiles usageOut
	r.get("/api/v1/clusters/demo/schemas/audit.user-actions.v1-value/usage", &audit)
	if len(audit.Topics) != 1 || audit.Topics[0].RetentionMs == nil || *audit.Topics[0].RetentionMs != 7*24*3600*1000 || audit.Topics[0].Compacted {
		t.Errorf("retention of the audit: %+v", audit.Topics)
	}
	r.get("/api/v1/clusters/demo/schemas/customers.profiles.v1-value/usage", &profiles)
	if len(profiles.Topics) != 1 || profiles.Topics[0].RetentionMs != nil || !profiles.Topics[0].Compacted {
		t.Errorf("a compacted topic: %+v", profiles.Topics)
	}
	if ms := usageRetention(&source.Topic{ConfigUnread: true}); ms != nil {
		t.Errorf("configuration unread: %d", *ms)
	}
	for policy, want := range map[string]bool{"compact": true, "compact,delete": false, "delete": false, "": false} {
		if got := compactsOnly(policy); got != want {
			t.Errorf("compacted %q: %v", policy, got)
		}
	}
}

// One reading measures no speed: what is written to the topic and what is read of it are then not known, and not 0.
func TestTheUsageOfASubjectSaysNoRateThatIsNotMeasured(t *testing.T) {
	r := rigWith(t, schemasSim)
	topic := func() usageTopic {
		t.Helper()
		var u usageOut
		if status := r.get("/api/v1/clusters/demo/schemas/clickstream-value/usage", &u); status != 200 || len(u.Topics) != 1 || len(u.Topics[0].Readers) == 0 {
			t.Fatalf("usage: %d, %+v", status, u)
		}
		return u.Topics[0]
	}
	r.run(1)
	u := topic()
	if u.Rate != nil {
		t.Errorf("after one reading: %v msg/s", *u.Rate)
	}
	for _, g := range u.Readers {
		if !g.RateUnknown || g.Rate != 0 {
			t.Errorf("after one reading, %s: %+v", g.Group, g)
		}
	}
	r.run(4)
	u = topic()
	if u.Rate == nil || *u.Rate == 0 {
		t.Errorf("after five readings: %v msg/s", orZero(u.Rate))
	}
	for _, g := range u.Readers {
		if g.RateUnknown {
			t.Errorf("after five readings, %s: %+v", g.Group, g)
		}
	}
}
