package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// The export follows the audit trail and the phases of the alerts by id, and the
// id of an event is made of it. When retention empties a table the next row must
// not take the id 1 again: the ids keep growing, so that a cursor is never ahead
// of what is written next and no event is taken for one that was sent.
func TestIdsOfTheJournalsNeverStartAgain(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	write := func(n int) {
		t.Helper()
		for range n {
			if err := st.Audit(ctx, "alice", "login", "", nil); err != nil {
				t.Fatal(err)
			}
			if err := st.Notify(ctx, "prod", nil, []byte(`{"phase":"start"}`), clk.Now().UnixMilli()); err != nil {
				t.Fatal(err)
			}
			clk.Advance(time.Minute)
		}
	}
	heads := func() (int64, int64) { return mustHeads(t, st) }

	write(3)
	if a, n := heads(); a != 3 || n != 3 {
		t.Fatalf("heads %d %d", a, n)
	}
	// Retention takes everything.
	if n, err := st.PruneAudit(ctx, clk.Now().Add(time.Hour).UnixMilli()); err != nil || n != 3 {
		t.Fatalf("pruned %d %v", n, err)
	}
	if a, n := heads(); a != 0 || n != 0 {
		t.Fatalf("heads of the emptied tables: %d %d", a, n)
	}
	// A target that begins now begins after the last id given, not at 0, so that
	// the rows to come are not counted as lost.
	now := clk.Now().UnixMilli()
	if id, err := st.AuditBefore(ctx, now); err != nil || id != 3 {
		t.Errorf("start of the audit trail: %d %v", id, err)
	}
	if id, err := st.AlertEventBefore(ctx, now); err != nil || id != 3 {
		t.Errorf("start of the journal: %d %v", id, err)
	}

	write(2)
	audits, err := st.AuditsAfter(ctx, 0, 10)
	if err != nil || len(audits) != 2 || audits[0].ID != 4 || audits[1].ID != 5 {
		t.Errorf("audit trail after the purge: %+v %v", audits, err)
	}
	phases, err := st.AlertEventsAfter(ctx, 0, 10)
	if err != nil || len(phases) != 2 || phases[0].ID != 4 || phases[1].ID != 5 {
		t.Errorf("journal after the purge: %+v %v", phases, err)
	}
	// A cursor that stood at the last id before the purge reads exactly what came after.
	if audits, _ = st.AuditsAfter(ctx, 3, 10); len(audits) != 2 {
		t.Errorf("after the place kept before the purge: %+v", audits)
	}
	// A table that never held a row starts at 0.
	fresh, _ := open(t)
	if id, err := fresh.AuditBefore(ctx, now); err != nil || id != 0 {
		t.Errorf("start of an audit trail that is new: %d %v", id, err)
	}
}

// A database made before the ids were kept keeps its rows with their ids, and
// goes on from the highest; its tables and indexes are the same otherwise.
func TestAnOlderDatabaseKeepsTheIdsOfItsJournals(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "meta.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db, metaSchema[:9]); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO audit(id, ts, actor, action, target, details) VALUES (3, 1000, 'alice', 'login', NULL, NULL), (9, 2000, 'bob', 'topic.create', 'prod/t', '{"n":1}')`,
		`INSERT INTO alert_event(id, ts, cluster, payload) VALUES (5, 1500, 'prod', '{"phase":"start"}')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()

	st, err := Open(ctx, dir, clock.NewManual(time.UnixMilli(5000)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	audits, err := st.AuditsAfter(ctx, 0, 10)
	if err != nil || len(audits) != 2 || audits[0].ID != 3 || audits[0].Actor != "alice" || audits[0].Target != "" ||
		audits[1].ID != 9 || audits[1].Target != "prod/t" || string(audits[1].Details) != `{"n":1}` {
		t.Fatalf("audit trail: %+v %v", audits, err)
	}
	phases, err := st.AlertEventsAfter(ctx, 0, 10)
	if err != nil || len(phases) != 1 || phases[0].ID != 5 || phases[0].Cluster != "prod" || string(phases[0].Payload) != `{"phase":"start"}` {
		t.Fatalf("journal: %+v %v", phases, err)
	}
	if err := st.Audit(ctx, "carol", "login", "", nil); err != nil {
		t.Fatal(err)
	}
	if err := st.Notify(ctx, "prod", nil, []byte(`{"phase":"end"}`), 3000); err != nil {
		t.Fatal(err)
	}
	if a, n := mustHeads(t, st); a != 10 || n != 6 {
		t.Errorf("the ids go on from the highest: %d %d", a, n)
	}
	// Emptied, they still go on.
	if _, err := st.PruneAudit(ctx, 1_000_000); err != nil {
		t.Fatal(err)
	}
	if err := st.Audit(ctx, "dave", "login", "", nil); err != nil {
		t.Fatal(err)
	}
	if a, _ := mustHeads(t, st); a != 11 {
		t.Errorf("audit id after the purge: %d", a)
	}

	// The indexes of the dates are still there, and the tables are counted by
	// AUTOINCREMENT.
	for _, name := range []string{"audit_ts", "alert_event_ts"} {
		var n int
		if err := st.Meta.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = ?`, name).Scan(&n); err != nil || n != 1 {
			t.Errorf("index %s: %d %v", name, n, err)
		}
	}
	for _, table := range []string{"audit", "alert_event"} {
		var sql string
		if err := st.Meta.QueryRow(`SELECT sql FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&sql); err != nil || !strings.Contains(sql, "AUTOINCREMENT") {
			t.Errorf("table %s: %q %v", table, sql, err)
		}
	}
}

func mustHeads(t *testing.T, st *Store) (audit, alert int64) {
	t.Helper()
	return headOf(t, st, tableAudit), headOf(t, st, tableAlertEvent)
}

// headOf gives the last id of a table, 0 when it is empty.
func headOf(t *testing.T, st *Store, table string) int64 {
	t.Helper()
	var id int64
	if err := st.Meta.QueryRow(`SELECT coalesce(max(id), 0) FROM ` + table).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}
