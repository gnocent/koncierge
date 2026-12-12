package store

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"
)

// subjectPlan gives the plan of SQLite for a query, one line a step.
func subjectPlan(t *testing.T, ctx context.Context, db *sql.DB, q string, args []any) string {
	t.Helper()
	rows, err := db.QueryContext(ctx, `EXPLAIN QUERY PLAN `+q, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		out = append(out, detail)
	}
	return strings.Join(out, "\n")
}

// Subjects reads exact objects, in the weeks and in the archive, and both use an index on the subject (the plan is read,
// not a time): the chronicle of an object must not read the events of the cluster.
func TestSubjectsFilterReadsByIndexInWeeksAndArchive(t *testing.T) {
	e := newHEnv(t)
	wk, due := e.oldWeek()
	if err := e.h.archiveWeek(e.ctx, wk); err != nil {
		t.Fatal(err)
	}
	if err := e.h.Retention(e.ctx, due); err != nil {
		t.Fatal(err)
	}
	from, to := hist0.UnixMilli()-1000, hist0.Add(40*24*time.Hour).UnixMilli()
	all, _, err := e.h.SearchEvents(e.ctx, from, to, EventFilter{}, 100, nil)
	if err != nil {
		t.Fatal(err)
	}
	only, _, err := e.h.SearchEvents(e.ctx, from, to, EventFilter{Subjects: []string{"fresh"}}, 100, nil)
	if err != nil || len(only) != 1 || len(all) != len(only) {
		t.Fatalf("the filter keeps %d of %d: %v", len(only), len(all), err)
	}
	if other, _, _ := e.h.SearchEvents(e.ctx, from, to, EventFilter{Subjects: []string{"orders"}}, 100, nil); len(other) != 0 {
		t.Errorf("another subject is not read: %d", len(other))
	}
	for _, ev := range only {
		if ev.Subject != "fresh" {
			t.Errorf("another subject: %s", ev.Subject)
		}
	}
	if none, _, _ := e.h.SearchEvents(e.ctx, from, to, EventFilter{Subjects: []string{"fre"}}, 100, nil); len(none) != 0 {
		t.Errorf("a subject is exact: %d", len(none))
	}
	if both, _, _ := e.h.SearchEvents(e.ctx, from, to, EventFilter{Subject: "orders", Subjects: []string{"fresh"}}, 100, nil); len(both) != 0 {
		t.Errorf("both conditions hold: %d", len(both))
	}

	cond, condArgs := EventFilter{Subjects: []string{"fresh", "orders"}}.where()
	srcs, err := e.h.eventSources(e.ctx, from, to)
	if err != nil {
		t.Fatal(err)
	}
	var sawArchive bool
	for _, src := range srcs {
		q := `SELECT id FROM ` + src.table + ` WHERE ts_hi >= ? AND ts_hi <= ?` + src.cond + cond
		args := append(append([]any{from, to}, src.args...), condArgs...)
		plan := subjectPlan(t, e.ctx, src.db, q, args)
		if !strings.Contains(plan, "USING") || !strings.Contains(plan, "subject") || strings.Contains(plan, "SCAN "+src.table) {
			t.Errorf("%s is not read by its subject index:\n%s", src.table, plan)
		}
		sawArchive = sawArchive || src.table == "event_archive"
	}
	if !sawArchive {
		t.Error("the archive was not a source")
	}
}
