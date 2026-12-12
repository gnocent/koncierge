package store

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"koncierge/internal/clock"
)

func logLine(logger string) ConnectLog {
	return ConnectLog{Cluster: "a", Connect: "main", Logger: logger, Level: "DEBUG", Before: "INFO", Addresses: "h1", Author: "eve", Audit: 7, DueMs: 99}
}

// Two takers on the same logger at once: one line is written, the other is refused; the line is written preparing, and a rendered
// line frees the logger.
func TestConnectLogTwoTakersOneLine(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = st.TakeConnectLog(ctx, logLine("io.debezium"))
		}()
	}
	wg.Wait()
	ok := 0
	for _, e := range errs {
		switch {
		case e == nil:
			ok++
		case !errors.Is(e, ErrConnectLogBusy):
			t.Fatalf("unexpected: %v", e)
		}
	}
	if ok != 1 {
		t.Fatalf("%d takers passed, want 1", ok)
	}
	rows, err := st.ConnectLogsNotRendered(ctx, "a", "main", "io.debezium")
	if err != nil || len(rows) != 1 || rows[0].State != ConnectLogPreparing || rows[0].FromMs != t0.UnixMilli() || rows[0].Before != "INFO" {
		t.Fatalf("rows: %+v %v", rows, err)
	}
	// Another logger, and another Connect cluster, are free.
	if _, err := st.TakeConnectLog(ctx, logLine("io.debezium.postgres")); err != nil {
		t.Errorf("another logger: %v", err)
	}
	other := logLine("io.debezium")
	other.Connect = "batch"
	if _, err := st.TakeConnectLog(ctx, other); err != nil {
		t.Errorf("another connect: %v", err)
	}
	// Every state not rendered keeps the logger; a rendered one frees it.
	l := rows[0]
	for _, s := range []string{ConnectLogRunning, ConnectLogChanged, ConnectLogFailed} {
		l.State = s
		if err := st.UpdateConnectLog(ctx, l); err != nil {
			t.Fatal(err)
		}
		if _, err := st.TakeConnectLog(ctx, logLine("io.debezium")); !errors.Is(err, ErrConnectLogBusy) {
			t.Errorf("%s: %v", s, err)
		}
	}
	l.State, l.EndedMs, l.Tries, l.RevertAudit, l.Error = ConnectLogDone, 5, 2, 12, "x"
	if err := st.UpdateConnectLog(ctx, l); err != nil {
		t.Fatal(err)
	}
	got, err := st.ConnectLogByID(ctx, l.ID)
	if err != nil || got.State != ConnectLogDone || got.EndedMs != 5 || got.Tries != 2 || got.RevertAudit != 12 || got.Error != "x" {
		t.Fatalf("by id: %+v %v", got, err)
	}
	if _, err := st.TakeConnectLog(ctx, logLine("io.debezium")); err != nil {
		t.Errorf("after done: %v", err)
	}
	if err := st.UpdateConnectLog(ctx, ConnectLog{ID: 999}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown line: %v", err)
	}
	if _, err := st.ConnectLogByID(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown id: %v", err)
	}
}

// The lines not rendered of a logger, of a Connect cluster and of all are listed oldest first; the rendered ones are not.
func TestConnectLogNotRenderedOfALogger(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	for _, lg := range []string{"x.a", "x.b", "x.c"} {
		if _, err := st.TakeConnectLog(ctx, logLine(lg)); err != nil {
			t.Fatal(err)
		}
	}
	other := logLine("x.a")
	other.Cluster = "b"
	if _, err := st.TakeConnectLog(ctx, other); err != nil {
		t.Fatal(err)
	}
	all, _ := st.ConnectLogsNotRendered(ctx, "", "", "")
	mine, _ := st.ConnectLogsNotRendered(ctx, "a", "main", "")
	one, _ := st.ConnectLogsNotRendered(ctx, "a", "main", "x.b")
	if len(all) != 4 || len(mine) != 3 || len(one) != 1 || one[0].Logger != "x.b" || mine[0].Logger != "x.a" {
		t.Fatalf("all %d mine %d one %+v", len(all), len(mine), one)
	}
	mine[1].State = ConnectLogAbandoned
	if err := st.UpdateConnectLog(ctx, mine[1]); err != nil {
		t.Fatal(err)
	}
	if mine, _ = st.ConnectLogsNotRendered(ctx, "a", "main", ""); len(mine) != 2 {
		t.Errorf("abandoned still listed: %d", len(mine))
	}
}

// A base of v31 migrates: the table is there, its older lines untouched.
func TestConnectLogMigrationOfAV31Base(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "meta.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db, metaSchema[:len(metaSchema)-1]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO audit(ts, actor, action, target, details) VALUES (5, 'a', 'topic.delete', 'atelier/x', '{}')`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	st, err := Open(ctx, dir, clock.NewManual(time.UnixMilli(9)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.TakeConnectLog(ctx, logLine("x.a")); err != nil {
		t.Fatal(err)
	}
	if es, err := st.Audits(ctx, 10, 0); err != nil || len(es) != 1 {
		t.Errorf("audit after the step: %+v %v", es, err)
	}
}
