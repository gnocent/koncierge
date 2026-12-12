package clusters

import (
	"context"
	"testing"

	"koncierge/internal/api"
	"koncierge/internal/store"
)

func auditSummaryRequest(width int64) api.AuditSummaryRequest {
	return api.AuditSummaryRequest{AuditChangeRequest: api.AuditChangeRequest{}, Width: width, Counts: true}
}

// The counter of the summary counts the changes of each cluster by column and family without reading them, and a cluster whose
// history cannot answer is told in Missing without stopping the others.
func TestAuditSummaryCountsByColumnAndTellsTheClusterThatFails(t *testing.T) {
	rr := serveRoles(t, `
auth:
  mode: local
clusters:
  - {id: a, sim: small}
  - {id: b, sim: small}
`)
	ctx := context.Background()
	ca, _ := rr.reg.Get("a")
	cb, _ := rr.reg.Get("b")
	const width = int64(1) << 50 // one column holds the whole journal
	record := func(c *Cluster, typ string) {
		t.Helper()
		if ok, err := c.History().RecordEvent(ctx, typ, store.SevInfo, "t", 0, nil); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	record(ca, store.EvTopicCreated)
	record(ca, store.EvTopicDeleted)
	record(ca, store.EvACLAdded)
	record(cb, store.EvTopicCreated)

	h := &handlers{reg: rr.reg}
	got, err := h.readAuditSummary(ctx, auditSummaryRequest(width))
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 4 || len(got.Missing) != 0 {
		t.Fatalf("total %d, missing %v", got.Total, got.Missing)
	}
	if len(got.Columns) != 1 || got.Columns[0].Total != 4 {
		t.Errorf("columns %v", got.Columns)
	}
	if got.Families[store.FamilyTopics] != 3 || got.Families[store.FamilyACL] != 1 || got.Clusters[0].Name != "a" && got.Clusters[1].Name != "a" {
		t.Errorf("families %v, clusters %v", got.Families, got.Clusters)
	}
	if len(got.Retention) != 2 {
		t.Errorf("retention %v", got.Retention)
	}

	// b's history is closed: it cannot count, it is in Missing, and a still answers.
	cb.History().Close()
	got, err = h.readAuditSummary(ctx, auditSummaryRequest(width))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Missing) != 1 || got.Missing[0] != "b" || got.Total != 3 {
		t.Errorf("missing %v, total %d", got.Missing, got.Total)
	}
	if len(got.Retention) != 2 {
		t.Errorf("a cluster that fails still has its retention: %v", got.Retention)
	}
}
