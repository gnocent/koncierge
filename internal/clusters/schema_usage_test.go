package clusters

import "testing"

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
