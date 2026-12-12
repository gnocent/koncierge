package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// The columns that the audit trail computes from its target and its details: the cluster is what comes before the first
// slash, the subject what follows it, the requester the "requested_by" key of the details; a target without a slash has no
// cluster, and details that are absent or not JSON give no requester.
func TestAuditColumnsFollowTargetAndDetails(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	st.Audit(ctx, "a", "topic.create", "atelier/orders", nil)
	st.Audit(ctx, "a", "messages.read", "atelier/orders/2", map[string]any{"requested_by": "bob"})
	st.Audit(ctx, "a", "token.create", "agent", nil)
	st.Audit(ctx, "a", "login", "", nil)
	st.Meta.ExecContext(ctx, `INSERT INTO audit(ts, actor, action, target, details) VALUES (1, 'a', 'x', 'c/t', 'not json')`)
	type row struct{ cluster, subject, req sql.NullString }
	got := map[string]row{}
	rows, err := st.Meta.QueryContext(ctx, `SELECT coalesce(target, ''), cluster, subject, requested_by FROM audit`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var tg string
		var r row
		if err := rows.Scan(&tg, &r.cluster, &r.subject, &r.req); err != nil {
			t.Fatal(err)
		}
		got[tg] = r
	}
	want := map[string][3]string{
		"atelier/orders":   {"atelier", "orders", ""},
		"atelier/orders/2": {"atelier", "orders/2", "bob"},
		"agent":            {"", "", ""},
		"":                 {"", "", ""},
		"c/t":              {"c", "t", ""},
	}
	for tg, w := range want {
		r, ok := got[tg]
		if !ok {
			t.Errorf("target %q: no row", tg)
			continue
		}
		for i, v := range []sql.NullString{r.cluster, r.subject, r.req} {
			if v.String != w[i] || v.Valid != (w[i] != "") {
				t.Errorf("target %q column %d: %+v, want %q", tg, i, v, w[i])
			}
		}
	}
}

// A base of before the step migrates with its entries, which then have their columns.
func TestAuditColumnsOnAnOlderBase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "meta.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db, metaSchema[:len(metaSchema)-1]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO audit(ts, actor, action, target, details) VALUES (5, 'a', 'topic.delete', 'atelier/x', '{"requested_by":"eve"}')`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	st, err := Open(ctx, dir, clock.NewManual(time.UnixMilli(9)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var cl, req string
	if err := st.Meta.QueryRowContext(ctx, `SELECT cluster, requested_by FROM audit`).Scan(&cl, &req); err != nil || cl != "atelier" || req != "eve" {
		t.Errorf("columns of an old entry: %q %q %v", cl, req, err)
	}
	if es, err := st.Audits(ctx, 10, 0); err != nil || len(es) != 1 || es[0].Target != "atelier/x" {
		t.Errorf("entries after the step: %+v %v", es, err)
	}
}

// The filters by author, by cluster and by requester go through their index.
func TestAuditIndexesServeTheFilters(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	for q, idx := range map[string]string{
		`SELECT id FROM audit WHERE actor = 'bob' ORDER BY id DESC LIMIT 50`:        "audit_actor",
		`SELECT id FROM audit WHERE cluster = 'atelier' ORDER BY id DESC LIMIT 50`:  "audit_cluster",
		`SELECT id FROM audit WHERE requested_by = 'bob' ORDER BY id DESC LIMIT 50`: "audit_requested",
	} {
		rows, err := st.Meta.QueryContext(ctx, `EXPLAIN QUERY PLAN `+q)
		if err != nil {
			t.Fatal(err)
		}
		var plan []string
		for rows.Next() {
			var a, b, c int
			var d string
			rows.Scan(&a, &b, &c, &d)
			plan = append(plan, d)
		}
		rows.Close()
		if !strings.Contains(strings.Join(plan, " | "), idx) {
			t.Errorf("%s: plan %v does not use %s", q, plan, idx)
		}
	}
}

// Report only: how long the three indexes take to build on a big trail. Run with KC_AUDIT_BENCH=<directory on the disk to
// measure> (a million entries by default, KC_AUDIT_BENCH_N to change).
func TestAuditIndexBuildTime(t *testing.T) {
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
	db, err := OpenDB(filepath.Join(d, "meta.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := Migrate(ctx, db, metaSchema[:len(metaSchema)-1]); err != nil {
		t.Fatal(err)
	}
	tx, _ := db.Begin()
	stmt, _ := tx.Prepare(`INSERT INTO audit(ts, actor, action, target, details) VALUES (?,?,?,?,?)`)
	for i := 0; i < n; i++ {
		stmt.Exec(int64(i)*30, fmt.Sprintf("user%d", i%60), []string{"messages.read", "topic.create", "action.topic.delete"}[i%3],
			fmt.Sprintf("cl%d/topic-%d", i%40, i%500), `{"requested_by":"user3","via":"ui"}`)
	}
	tx.Commit()
	t0 := time.Now()
	if err := Migrate(ctx, db, metaSchema); err != nil {
		t.Fatal(err)
	}
	t.Logf("step (3 columns, 3 indexes) on %d entries in %s: %s", n, d, time.Since(t0))
}
