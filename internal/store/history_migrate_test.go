package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
)

// v1Week is a week file written by the code of the v1 (dc255f0), from a
// simulated cluster.
const v1Week = "2026-W44.db"

type v1Block struct {
	kind, key       string
	step, start, sg int64
	data            []byte
}

// TestMigrationFromV1 opens a week written by the v1: every block, event and
// topology of the file reads the same afterwards.
func TestMigrationFromV1(t *testing.T) {
	dir := t.TempDir()
	wkDir := filepath.Join(dir, "clusters", "v1")
	if err := os.MkdirAll(wkDir, 0o750); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join("testdata", v1Week))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(wkDir, v1Week)
	if err := os.WriteFile(path, raw, 0o640); err != nil {
		t.Fatal(err)
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	var blocks []v1Block
	ctx := context.Background()
	err = queryRows(ctx, db, `SELECT kind, key, step, start, seg, data FROM series`, nil, func(r *sql.Rows) error {
		var b v1Block
		if err := r.Scan(&b.kind, &b.key, &b.step, &b.start, &b.sg, &b.data); err != nil {
			return err
		}
		blocks = append(blocks, b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var events, captures int
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM event), (SELECT COUNT(*) FROM capture)`).Scan(&events, &captures); err != nil {
		t.Fatal(err)
	}
	var last int64
	if err := db.QueryRow(`SELECT MAX(ts) FROM capture`).Scan(&last); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if len(blocks) == 0 || captures == 0 {
		t.Fatalf("empty fixture: %d blocks, %d captures", len(blocks), captures)
	}

	h, err := OpenHistory(ctx, dir, "v1", clock.NewManual(time.UnixMilli(last)), config.Retention{})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	// Every block found by its kind and key, with the same bytes.
	type blockID struct {
		kind, key   string
		step, start int64
	}
	stored := map[blockID][]byte{}
	for _, b := range blocks {
		got, err := h.GetSeries(ctx, b.kind, b.key, b.start, b.start)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, g := range got {
			if int64(g.Step) == b.step && g.Start == b.start && bytes.Equal(g.Data, b.data) {
				found = true
			}
		}
		if !found {
			t.Fatalf("block lost: %s %s step %d start %d", b.kind, b.key, b.step, b.start)
		}
		stored[blockID{b.kind, b.key, b.step, b.start}] = b.data
	}
	d, err := h.week(ctx, WeekOf(last), false)
	if err != nil || d == nil {
		t.Fatalf("week: %v %v", d, err)
	}
	var n, v int
	if err := d.r.QueryRowContext(ctx, `SELECT COUNT(*) FROM series_block`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != len(blocks) {
		t.Errorf("%d blocks after the migration, %d before", n, len(blocks))
	}
	if err := d.r.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	if v != len(weekSchema) {
		t.Errorf("schema step %d", v)
	}
	var nv, nc int
	if err := d.r.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM event), (SELECT COUNT(*) FROM capture)`).Scan(&nv, &nc); err != nil {
		t.Fatal(err)
	}
	if nv != events || nc != captures {
		t.Errorf("events %d, captures %d; before %d, %d", nv, nc, events, captures)
	}
	if topo, _, err := h.StateAt(ctx, last); err != nil || topo == nil || len(topo.Topics) == 0 {
		t.Errorf("StateAt: %v %v", topo, err)
	}

	// The migrated file takes new writes, in the same blocks as before.
	key := blocks[0]
	data := append(bytes.Clone(key.data), 0)
	put := SeriesBlock{Key: key.key, Start: key.start, Step: int32(key.step), Data: data}
	if err := h.PutSeries(ctx, key.kind, []SeriesBlock{put}); err != nil {
		t.Fatal(err)
	}
	got, err := h.GetSeries(ctx, key.kind, key.key, key.start, key.start)
	if err != nil {
		t.Fatal(err)
	}
	if !containsData(got, data) {
		t.Error("write after the migration not read back")
	}
}

func containsData(blocks []SeriesBlock, data []byte) bool {
	for _, b := range blocks {
		if bytes.Equal(b.Data, data) {
			return true
		}
	}
	return false
}

// TestDataDirWithURICharacters keeps each database in its own file: left as it
// is, a # ends the file name of a SQLite URI and all of them share one file.
func TestDataDirWithURICharacters(t *testing.T) {
	e := &henv{t: t, ctx: context.Background(), dir: filepath.Join(t.TempDir(), "data#1?%41"), clk: clock.NewManual(hist0)}
	s, err := Open(e.ctx, e.dir, e.clk)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	e.open()
	defer e.h.Close()
	e.ingest(baseTopo(hist0.UnixMilli()), CaptureOK)
	for _, path := range []string{"meta.db", filepath.Join("clusters", "c1", WeekOf(hist0.UnixMilli()).Key+".db")} {
		if _, err := os.Stat(filepath.Join(e.dir, path)); err != nil {
			t.Error(err)
		}
	}
}

func TestNewerSchemaRefused(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	clk := clock.NewManual(time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC))
	h, err := OpenHistory(ctx, dir, "c", clk, config.Retention{})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.PutSeries(ctx, "end", []SeriesBlock{{Key: "a/0", Start: clk.Now().Unix(), Step: 15, Data: []byte{1}}}); err != nil {
		t.Fatal(err)
	}
	h.Close()
	path := filepath.Join(dir, "clusters", "c", WeekOf(clk.Now().UnixMilli()).Key+".db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, len(weekSchema)+1)); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if h, err := OpenHistory(ctx, dir, "c", clk, config.Retention{}); !errors.Is(err, ErrNewerSchema) {
		if err == nil {
			h.Close()
		}
		t.Fatalf("a newer file opened: %v", err)
	}
}

func TestSeriesQueriesUseTheirIndex(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewManual(time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC))
	h, err := OpenHistory(ctx, t.TempDir(), "c", clk, config.Retention{})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if err := h.PutSeries(ctx, "end", []SeriesBlock{{Key: "a/0", Start: clk.Now().Unix(), Step: 15, Data: []byte{1}}}); err != nil {
		t.Fatal(err)
	}
	d, err := h.week(ctx, WeekOf(clk.Now().UnixMilli()), false)
	if err != nil {
		t.Fatal(err)
	}
	// The queries of the store themselves (history_blocks.go), not a copy of their text: the key of the blocks is
	// (step, start, kid, seg), a series is read by a seek in each slice, and none may scan the table.
	list, err := json.Marshal([]int64{1, 2})
	if err != nil {
		t.Fatal(err)
	}
	type probe struct {
		query string
		args  []any
	}
	for _, p := range []probe{
		{blockStartsSQL, []any{15, 1, 2}},
		{blockStepsSQL, nil},
		{kindBlocksSQL, []any{15, 1, 2, 1, 5}},
		{blocksOfSQL, []any{15, string(list), 1, 2}},
		{seriesKeysSQL, []any{"end", 15, 1, 2}},
		{`DELETE FROM series_block WHERE kid IN (SELECT id FROM series_key WHERE kind = 'end') AND step = 15 AND start < 1`, nil},
	} {
		q := p.query
		var plan []string
		err := queryRows(ctx, d.r, `EXPLAIN QUERY PLAN `+q, p.args, func(r *sql.Rows) error {
			var id, parent, notused int
			var detail string
			if err := r.Scan(&id, &parent, &notused, &detail); err != nil {
				return err
			}
			plan = append(plan, detail)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if text := strings.Join(plan, " | "); strings.Contains(text, "SCAN b") || strings.Contains(text, "SCAN series_block") {
			t.Errorf("a whole scan of the blocks: %s\n%s", text, q)
		}
	}
}

// TestPutSeriesInBatches writes more blocks than a transaction takes.
func TestPutSeriesInBatches(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewManual(time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC))
	h, err := OpenHistory(ctx, t.TempDir(), "c", clk, config.Retention{})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	blocks := make([]SeriesBlock, seriesBatch+5)
	for i := range blocks {
		blocks[i] = SeriesBlock{Key: fmt.Sprintf("t/%d", i), Start: clk.Now().Unix(), Step: 15, Data: []byte{1}}
	}
	if err := h.PutSeries(ctx, "end", blocks); err != nil {
		t.Fatal(err)
	}
	keys, err := h.SeriesKeys(ctx, "end", clk.Now().Unix(), clk.Now().Unix())
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != len(blocks) {
		t.Errorf("%d keys", len(keys))
	}
}

func TestCompactClosedWeek(t *testing.T) {
	ctx := context.Background()
	begin := time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC) // a Monday
	clk := clock.NewManual(begin)
	ret := config.Retention{Fine: 3 * time.Hour, Coarse: 72 * time.Hour, Aggregates: 360 * time.Hour, Topology: 360 * time.Hour}
	h, err := OpenHistory(ctx, t.TempDir(), "c", clk, ret)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	big := bytes.Repeat([]byte{7}, 2000)
	blocks := make([]SeriesBlock, 20000)
	for i := range blocks {
		blocks[i] = SeriesBlock{Key: fmt.Sprintf("t/%d", i), Start: begin.Unix(), Step: 60, Data: big}
	}
	if err := h.PutSeries(ctx, "end", blocks); err != nil {
		t.Fatal(err)
	}
	keep := SeriesBlock{Key: "kept", Start: begin.Unix(), Step: 300, Data: []byte{9}}
	if err := h.PutSeries(ctx, "topic_end", []SeriesBlock{keep}); err != nil {
		t.Fatal(err)
	}
	before := h.Weeks()[0].SizeBytes

	// While the week runs, nothing moves.
	if err := h.Compact(ctx, begin.Add(24*time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if got := h.Weeks()[0].SizeBytes; got != before {
		t.Errorf("an open week was rewritten: %d, then %d", before, got)
	}
	// Closed, and its detail gone: the disk comes back, the rest stays.
	done := begin.Add(8 * 24 * time.Hour)
	if _, err := h.PruneSeries(ctx, "end", 60, done.Unix()); err != nil {
		t.Fatal(err)
	}
	if err := h.Compact(ctx, done.Add(72*time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	after := h.Weeks()[0].SizeBytes
	if after*5 > before {
		t.Errorf("the file went from %d to %d bytes", before, after)
	}
	got, err := h.GetSeries(ctx, "topic_end", "kept", begin.Unix(), begin.Unix())
	if err != nil || len(got) != 1 {
		t.Fatalf("after the compaction: %v %v", got, err)
	}
	// Once only.
	d, err := h.week(ctx, h.weekList()[0], false)
	if err != nil {
		t.Fatal(err)
	}
	var at string
	if err := d.r.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'compacted'`).Scan(&at); err != nil {
		t.Fatal(err)
	}
	if err := h.Compact(ctx, done.Add(96*time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	var again string
	if err := d.r.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'compacted'`).Scan(&again); err != nil || again != at {
		t.Errorf("compacted again: %s, then %s (%v)", at, again, err)
	}
}

// The time band counts the events of a window from the index alone.
func TestBandEventsReadOnlyTheIndex(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewManual(time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC))
	h, err := OpenHistory(ctx, t.TempDir(), "c", clk, config.Retention{})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	d, err := h.week(ctx, WeekOf(clk.Now().UnixMilli()), true)
	if err != nil {
		t.Fatal(err)
	}
	var plan []string
	err = queryRows(ctx, d.r, `EXPLAIN QUERY PLAN `+bandEventsQuery, []any{1, 1, 1, 2}, func(r *sql.Rows) error {
		var id, parent, notused int
		var detail string
		if err := r.Scan(&id, &parent, &notused, &detail); err != nil {
			return err
		}
		plan = append(plan, detail)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if text := strings.Join(plan, " | "); !strings.Contains(text, "COVERING INDEX event_group") {
		t.Errorf("the rows of the events are read: %s", text)
	}
}

// The rewrite puts the temporary tables of its connection on disk, and gives
// it back to the pool with them in memory again.
func TestVacuumGivesBackItsConnection(t *testing.T) {
	ctx := context.Background()
	db, err := OpenDB(filepath.Join(t.TempDir(), "w.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, `CREATE TABLE t (v BLOB); INSERT INTO t VALUES (randomblob(100000))`); err != nil {
		t.Fatal(err)
	}
	if err := vacuum(ctx, db); err != nil {
		t.Fatal(err)
	}
	var store int
	if err := db.QueryRowContext(ctx, `PRAGMA temp_store`).Scan(&store); err != nil {
		t.Fatal(err)
	}
	if store != 2 { // MEMORY
		t.Errorf("temp_store %d after the rewrite", store)
	}
}
