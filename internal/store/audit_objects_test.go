package store

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
)

func TestAuditObjectsReadsOnlyTheSubjectsAndTheWindowByAnIndex(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, t.TempDir(), clock.NewManual(time.UnixMilli(1_000_000)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	put := func(ts int64, action, target string) {
		if _, err := st.Meta.Exec(`INSERT INTO audit(ts, actor, action, target, details) VALUES (?,?,?,?,?)`, ts, "alice", action, target, `{"secret":"x"}`); err != nil {
			t.Fatal(err)
		}
	}
	put(100, "action.topic.config", "prod/orders")
	put(110, "action.topic.config", "prod/other")
	put(120, "action.topic.config", "dev/orders")          // another cluster
	put(130, "action.started.topic.config", "prod/orders") // begun only
	put(140, "action.failed.topic.config", "prod/orders")  // failed
	put(150, "messages.read", "prod/orders")               // not a gesture
	put(900, "action.topic.delete", "prod/orders")         // out of the window
	put(160, "action.offsets.delete", "prod/billing")
	got, cut, err := st.AuditObjects(ctx, "prod", []string{"orders", "billing"}, 0, 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Ts != 160 || got[1].Ts != 100 || cut || len(got[0].Details) != 0 {
		t.Errorf("entries %+v cut=%v", got, cut)
	}
	// The query is not a scan of the trail: it goes by the index of the cluster or of the dates.
	rows, err := st.rdb.Query(`EXPLAIN QUERY PLAN `+auditObjectsSQL(2), "prod", "orders", "billing", 0, 500)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var a, b, c int
		var d string
		rows.Scan(&a, &b, &c, &d)
		plan = append(plan, d)
	}
	if p := strings.Join(plan, " | "); !strings.Contains(p, "audit_cluster") && !strings.Contains(p, "audit_ts") || strings.Contains(p, "SCAN audit ") {
		t.Errorf("plan: %s", p)
	}
	// Past the bound, it is said.
	for i := 0; i < AuditObjectsMax+3; i++ {
		put(int64(200+i), "action.topic.config", fmt.Sprint("prod/orders"))
	}
	if got, cut, _ := st.AuditObjects(ctx, "prod", []string{"orders"}, 0, 5000); len(got) != AuditObjectsMax || !cut {
		t.Errorf("bound: %d %v", len(got), cut)
	}
}
