package store

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// Report only, like TestAuditIndexBuildTime: how long the reads of the page of the journal take on a big trail, on the disk that
// KC_AUDIT_BENCH names (a million entries over a year by default, KC_AUDIT_BENCH_N to change). The numbers are logged, nothing is asserted.
func TestAuditReadsOnABigTrail(t *testing.T) {
	dir := os.Getenv("KC_AUDIT_BENCH")
	if dir == "" {
		t.Skip("KC_AUDIT_BENCH not set")
	}
	n := 1_000_000
	if v := os.Getenv("KC_AUDIT_BENCH_N"); v != "" {
		fmt.Sscan(v, &n)
	}
	ctx := context.Background()
	d, err := os.MkdirTemp(dir, "auditbench")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(d)
	year := (365 * 24 * time.Hour).Milliseconds()
	end := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC).UnixMilli()
	st, err := Open(ctx, d, clock.NewManual(time.UnixMilli(end)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	tx, _ := st.Meta.Begin()
	stmt, _ := tx.Prepare(`INSERT INTO audit(ts, actor, action, target, details) VALUES (?,?,?,?,?)`)
	step := year / int64(n)
	for i := 0; i < n; i++ {
		stmt.Exec(end-year+int64(i)*step, fmt.Sprintf("user%d", i%60), []string{"messages.read", "action.topic.config", "action.topic.delete"}[i%3],
			fmt.Sprintf("cl%d/topic-%d", i%40, i%500), `{"requested_by":"user3","via":"ui"}`)
	}
	tx.Commit()
	timed := func(what string, f func()) {
		best := time.Hour
		for range 3 {
			t0 := time.Now()
			f()
			best = min(best, time.Since(t0))
		}
		t.Logf("%-62s %s", what, best)
	}
	timed("max(id), min(id) in one query (before)", func() {
		var a, b int64
		st.rdb.QueryRowContext(ctx, `SELECT max(id), min(id) FROM audit`).Scan(&a, &b)
	})
	timed("max(id) then min(id), two queries (after)", func() {
		var a, b int64
		st.rdb.QueryRowContext(ctx, `SELECT max(id) FROM audit`).Scan(&a)
		st.rdb.QueryRowContext(ctx, `SELECT min(id) FROM audit`).Scan(&b)
	})
	timed("page of the old contract, all (100 entries)", func() { st.AuditsFind(ctx, AuditQuery{Limit: 100}) })
	timed("page of the old contract, one cluster", func() {
		st.AuditsFind(ctx, AuditQuery{Scope: AuditScope{Prefix: "cl7/"}, Clusters: []string{"cl7"}, Limit: 100})
	})
	timed("page with a period of 24 h", func() { st.AuditsFind(ctx, AuditQuery{From: end - 24*time.Hour.Milliseconds(), Limit: 100}) })
	timed("page of an author, 24 h", func() {
		st.AuditsFind(ctx, AuditQuery{Actor: "user7", From: end - 24*time.Hour.Milliseconds(), Limit: 100})
	})
	timed("Mes actions of a person (all the year)", func() { st.AuditsFind(ctx, AuditQuery{Mine: "user7", Limit: 100}) })
	timed("text search without a result (budget of 500 000)", func() { st.AuditsFind(ctx, AuditQuery{Text: "no-such-text-anywhere", Limit: 100}) })
	timed("AuditHours over the 90 days before today", func() { st.AuditHours(ctx, end-90*24*time.Hour.Milliseconds(), end) })
	clusters := []string{"cl1", "cl2", "cl3", "cl4", "cl5"}
	timed("AuditNearPage over the whole year, 5 clusters (before)", func() { st.AuditNearPage(ctx, clusters, end-year, end) })
	hour := time.Hour.Milliseconds()
	timed("AuditNearPage, 5 groups of 10 minutes spread over the year (after)", func() {
		for g := range 5 {
			from := end - year + int64(g)*year/5
			st.AuditNearPage(ctx, clusters, from, from+10*60*1000)
		}
	})
	timed("AuditNearPage, one group of 10 minutes", func() { st.AuditNearPage(ctx, clusters, end-hour, end-hour+10*60*1000) })
}
