package store

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// Review 22: the gestures of 200 subjects are read by the index (cluster, ts), not by the one of the cluster alone (the whole trail).
func TestAuditObjectsPlanIsTheClusterAndDateIndex(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, t.TempDir(), clock.NewManual(time.UnixMilli(1_000_000)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	args := []any{"prod"}
	for i := 0; i < 200; i++ {
		args = append(args, fmt.Sprintf("topic-%d", i))
	}
	args = append(args, 0, 500)
	plan := subjectPlan(t, ctx, st.rdb, auditObjectsSQL(200), args)
	if !strings.Contains(plan, "USING INDEX audit_cluster_ts (cluster=? AND ts>? AND ts<?)") && !strings.Contains(plan, "USING INDEX audit_cluster_ts (cluster=?") || strings.Contains(plan, "SCAN audit") || strings.Contains(plan, "TEMP B-TREE") {
		t.Errorf("plan:\n%s", plan)
	}
}
