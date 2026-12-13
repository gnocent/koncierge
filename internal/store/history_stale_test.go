package store

import (
	"database/sql"
	"fmt"
	"maps"
	"path/filepath"
	"testing"
	"time"

	"koncierge/internal/source"
)

// staleAt reads the brokers set aside that the history shows at a date.
func (e *henv) staleAt(at int64) map[int32]source.Stale {
	e.t.Helper()
	topo, _, err := e.h.StateAt(e.ctx, at)
	if err != nil || topo == nil {
		e.t.Fatalf("StateAt(%d): %v %v", at, topo, err)
	}
	return topo.Stale
}

func (e *henv) wantStale(at int64, want map[int32]source.Stale) {
	e.t.Helper()
	if got := e.staleAt(at); !maps.Equal(got, want) {
		e.t.Errorf("stale at %d: %v, want %v", at, got, want)
	}
}

// A silence is written with the capture that first sees it, one row for as long as it lasts,
// and closed by the capture that no longer sees it: a date during it reads it, a date after
// does not, and a restart or a change of week keeps it.
func TestABrokerSetAsideIsKeptForTheDatesOfItsSilence(t *testing.T) {
	e := newHEnv(t)
	t0 := hist0.UnixMilli()
	base := baseTopo(t0)
	e.ingest(base, CaptureOK)

	step := func(from *source.Topology, d time.Duration, stale map[int32]source.Stale) *source.Topology {
		cur := next(from, d)
		cur.Stale = stale
		e.ingest(cur, CaptureOK)
		return cur
	}
	silence := map[int32]source.Stale{5: {Since: t0 + 30_000, ValuesAt: t0}}
	c1 := step(base, 30*time.Second, silence)
	c2 := step(c1, 30*time.Second, silence)
	if n := e.count(t0, `SELECT count(*) FROM broker_stale_iv`); n != 1 {
		t.Fatalf("%d rows for one silence", n)
	}
	e.reopen()
	c3 := step(c2, 30*time.Second, silence) // the mirror, read again, knows it
	if n := e.count(t0, `SELECT count(*) FROM broker_stale_iv`); n != 1 {
		t.Fatalf("%d rows after a restart", n)
	}
	c4 := step(c3, 30*time.Second, nil)

	e.wantStale(t0, nil)
	e.wantStale(c1.At-1, nil)
	e.wantStale(c1.At, silence)
	e.wantStale(c2.At+10_000, silence) // between two captures: the last one speaks
	e.wantStale(c3.At, silence)
	e.wantStale(c4.At, nil)
	e.wantStale(c4.At+3_600_000, nil)

	// A silence that begins again is another one, and a later one with other dates replaces it.
	again := map[int32]source.Stale{5: {Since: c4.At + 30_000, ValuesAt: c4.At}}
	c5 := step(c4, 30*time.Second, again)
	other := map[int32]source.Stale{5: {Since: c4.At + 30_000, ValuesAt: c4.At}, 2: {Since: c5.At + 30_000, ValuesAt: c5.At}}
	c6 := step(c5, 30*time.Second, other)
	e.wantStale(c5.At, again)
	e.wantStale(c6.At, other)
	e.wantStale(c1.At, silence) // the past is not rewritten
	if n := e.count(t0, `SELECT count(*) FROM broker_stale_iv`); n != 3 {
		t.Errorf("%d rows, want 3", n)
	}

	// A week later, the file of the new week is read alone: the open silences are carried over.
	late := step(c6, 7*24*time.Hour, other)
	if WeekOf(late.At).Key == WeekOf(t0).Key {
		t.Fatal("the capture is in the same week")
	}
	e.wantStale(late.At, other)
	cleared := step(late, 30*time.Second, nil)
	e.wantStale(cleared.At, nil)
	e.wantStale(late.At, other)
}

// A week file written before the table existed opens, reads without any silence, and takes the
// silences of the captures that follow.
func TestAWeekWithoutTheTableOfSilencesIsMigrated(t *testing.T) {
	e := newHEnv(t)
	t0 := hist0.UnixMilli()
	base := baseTopo(t0)
	e.ingest(base, CaptureOK)
	path := filepath.Join(e.dir, "clusters", "c1", WeekOf(t0).Key+".db")
	if err := e.h.Close(); err != nil {
		t.Fatal(err)
	}
	// What the code before this step left: the step is not applied.
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	last := 4 // the step before the table of silences; the steps after it (the order of the blocks) apply again
	for _, q := range []string{`DROP TABLE broker_stale_iv`, `DROP TABLE issue_iv`, fmt.Sprintf(`PRAGMA user_version = %d`, last)} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()

	e.clk.Advance(time.Millisecond)
	e.open()
	e.assertState(base)
	e.wantStale(t0, nil)
	var v int
	d, err := e.h.week(e.ctx, WeekOf(t0), false)
	if err != nil || d == nil {
		t.Fatalf("week: %v %v", d, err)
	}
	if err := d.r.QueryRowContext(e.ctx, `PRAGMA user_version`).Scan(&v); err != nil || v != len(weekSchema) {
		t.Fatalf("schema step %d, %v", v, err)
	}

	cur := next(base, 30*time.Second)
	cur.Stale = map[int32]source.Stale{3: {Since: cur.At, ValuesAt: t0}}
	e.ingest(cur, CaptureOK)
	e.wantStale(cur.At, cur.Stale)
	e.wantStale(t0, nil)
}
