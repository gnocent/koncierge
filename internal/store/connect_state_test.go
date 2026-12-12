package store

import (
	"context"
	"strconv"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
)

// The readings of a Connect cluster are kept in the marks: the first reading of a connector and of the cluster are
// never rewritten, the rest follows each reading, and a connector that is gone takes its row away.
func TestConnectStatesKeepTheirFirstReading(t *testing.T) {
	e := newHEnv(t)
	if _, _, found, err := e.h.ConnectStates(e.ctx, "main"); err != nil || found {
		t.Fatalf("before any reading: found=%v err=%v", found, err)
	}
	first := ConnectState{Connect: "main", Name: "a", FirstMs: 10, Created: true, FirstState: `{"first":1}`, AtMs: 10, WallMs: 11, State: `{"s":1}`, Config: `{}`}
	other := ConnectState{Name: "b", FirstMs: 10, FirstState: `{"first":2}`, AtMs: 10, WallMs: 11, State: `{"s":1}`, Config: `{}`}
	if err := e.h.PutConnectStates(e.ctx, []ConnectState{first, other}, ConnectRead{Connect: "main", SinceMs: 10, OkMs: 10}, nil); err != nil {
		t.Fatal(err)
	}
	later := first
	later.FirstMs, later.Created, later.FirstState = 99, false, `{"first":"rewritten"}`
	later.AtMs, later.WallMs, later.State, later.Traces, later.TraceDay, later.RecoveredMs = 40, 41, `{"s":2}`, 3, "2026-11-02", 7
	if err := e.h.PutConnectStates(e.ctx, []ConnectState{later}, ConnectRead{Connect: "main", SinceMs: 77, OkMs: 40, DownMs: 5}, []string{"b"}); err != nil {
		t.Fatal(err)
	}
	rows, read, found, err := e.h.ConnectStates(e.ctx, "main")
	if err != nil || !found {
		t.Fatal(found, err)
	}
	if read.SinceMs != 10 || read.OkMs != 40 || read.DownMs != 5 {
		t.Errorf("the readings: %+v (the first stays at 10)", read)
	}
	if len(rows) != 1 {
		t.Fatalf("the connector that is gone has its row: %+v", rows)
	}
	got := rows[0]
	if got.FirstMs != 10 || !got.Created || got.FirstState != `{"first":1}` {
		t.Errorf("the first reading was rewritten: %+v", got)
	}
	if got.AtMs != 40 || got.WallMs != 41 || got.State != `{"s":2}` || got.Traces != 3 || got.TraceDay != "2026-11-02" || got.RecoveredMs != 7 {
		t.Errorf("the last reading is not kept: %+v", got)
	}
	if err := e.h.DeleteConnectState(e.ctx, "main", "a"); err != nil {
		t.Fatal(err)
	}
	if rows, _, _, _ := e.h.ConnectStates(e.ctx, "main"); len(rows) != 0 {
		t.Errorf("after the delete: %+v", rows)
	}
}

// A Connect cluster that fails to write leaves nothing: the rows and the readings go together.
func TestConnectStatesAreWrittenAllOrNothing(t *testing.T) {
	e := newHEnv(t)
	ok := ConnectState{Name: "a", FirstState: "{}", State: "{}", Config: "{}"}
	if err := e.h.PutConnectStates(e.ctx, []ConnectState{ok}, ConnectRead{Connect: "main", SinceMs: 1, OkMs: 1}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := e.h.marks.ExecContext(e.ctx, `CREATE TRIGGER refuse BEFORE INSERT ON connector_state WHEN new.name = 'bad' BEGIN SELECT RAISE(ABORT, 'refused'); END`); err != nil {
		t.Fatal(err)
	}
	bad := ConnectState{Name: "bad", FirstState: "{}", State: "{}", Config: "{}"}
	if err := e.h.PutConnectStates(e.ctx, []ConnectState{bad}, ConnectRead{Connect: "main", SinceMs: 1, OkMs: 500}, []string{"a"}); err == nil {
		t.Fatal("the write that is refused went through")
	}
	rows, read, _, _ := e.h.ConnectStates(e.ctx, "main")
	if len(rows) != 1 || rows[0].Name != "a" || read.OkMs != 1 {
		t.Errorf("a write that failed left something: %+v %+v", rows, read)
	}
}

// A marks file written before the tables are migrated: the rows of the other tables stay.
func TestMarksBeforeTheConnectTablesAreMigrated(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	clk := clock.NewManual(time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC))
	h, err := OpenHistory(ctx, dir, "c", clk, config.Retention{})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.PutMarks(ctx, []byte("kept")); err != nil {
		t.Fatal(err)
	}
	// Back to the version before: the tables of Connect do not exist. The step of Connect (E1) is followed by that of the Schema Registry (E2):
	// its tables go too, since it is made again.
	for _, drop := range []string{`DROP TABLE connector_state`, `DROP TABLE connect_read`, `DROP TABLE schema_change`, `DROP TABLE schema_subject_state`, `DROP TABLE schema_follow`, `DROP TABLE newest_stamp`, `DROP TABLE client_seen`} {
		if _, err := h.marks.ExecContext(ctx, drop); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.marks.ExecContext(ctx, `PRAGMA user_version = `+strconv.Itoa(len(marksSchema)-4)); err != nil {
		t.Fatal(err)
	}
	h.Close()
	if h, err = OpenHistory(ctx, dir, "c", clk, config.Retention{}); err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if got, _ := h.Marks(ctx); string(got) != "kept" {
		t.Errorf("the marks: %q", got)
	}
	if _, _, found, err := h.ConnectStates(ctx, "main"); err != nil || found {
		t.Errorf("after the migration: found=%v err=%v", found, err)
	}
	var v int
	if err := h.marks.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&v); err != nil || v != len(marksSchema) {
		t.Errorf("user_version %d %v", v, err)
	}
}
