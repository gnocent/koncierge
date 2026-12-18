package store

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
)

// oldBlock is a block as the files of the key (kid, step, start, seg) held it.
type oldBlock struct {
	kind, key       string
	step, start, sg int64
	data            []byte
}

// oldWeekFile builds, in a data directory, a week file of the format before the order by time (the schema
// without its last step), holding blocks of several kinds, steps, slices and runs.

// bytimeStep is the index of the step of weekSchema that converts a week to the order by time; later steps (the
// intervals of problems) come after it.
const bytimeStep = 5

func oldWeekFile(t *testing.T, begin time.Time) (dir string, path string, blocks []oldBlock) {
	t.Helper()
	ctx := context.Background()
	dir = t.TempDir()
	wkDir := filepath.Join(dir, "clusters", "c")
	if err := os.MkdirAll(wkDir, 0o750); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(wkDir, WeekOf(begin.UnixMilli()).Key+".db")
	db, err := OpenDB(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := Migrate(ctx, db, weekSchema[:bytimeStep]); err != nil {
		t.Fatal(err)
	}
	var v int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil || v != bytimeStep {
		t.Fatalf("the old file is at step %d, %v", v, err)
	}
	type tier struct {
		kind string
		step int64
		span int64
		keys int
	}
	for _, tr := range []tier{{"end", 15, 3600, 7}, {"end", 60, 3600, 7}, {"commit", 60, 3600, 4}, {"topic_end", 300, 86400, 5}} {
		for k := range tr.keys {
			key := fmt.Sprintf("t%d/%d", k%3, k)
			if tr.kind == "topic_end" {
				key = fmt.Sprintf("t%d", k)
			}
			var kid int64
			if err := db.QueryRow(`INSERT INTO series_key(kind, key) VALUES (?,?) ON CONFLICT (kind, key) DO UPDATE SET kind = excluded.kind RETURNING id`, tr.kind, key).Scan(&kid); err != nil {
				t.Fatal(err)
			}
			for slice := range 30 {
				if tr.span == 86400 && slice >= 3 {
					break
				}
				for sg := int64(1); sg <= int64(1+slice%2); sg++ { // a restart in the hour: two runs
					b := oldBlock{tr.kind, key, tr.step, begin.Unix() + int64(slice)*tr.span, sg, fmt.Appendf(nil, "%s|%s|%d|%d|%d", tr.kind, key, tr.step, slice, sg)}
					if _, err := db.Exec(`INSERT INTO series_block(kid, step, start, seg, data) VALUES (?,?,?,?,?)`, kid, b.step, b.start, b.sg, b.data); err != nil {
						t.Fatal(err)
					}
					blocks = append(blocks, b)
				}
			}
		}
	}
	return dir, path, blocks
}

// A file of the old key opens, is converted once, and reads as it did: the same blocks for every read.
func TestAWeekOfTheOldKeyIsConvertedAtItsOpening(t *testing.T) {
	ctx := context.Background()
	begin := time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC) // a Monday
	dir, path, blocks := oldWeekFile(t, begin)
	h, err := OpenHistory(ctx, dir, "c", clock.NewManual(begin.Add(24*time.Hour)), config.Retention{})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()

	d, err := h.week(ctx, WeekOf(begin.UnixMilli()), false)
	if err != nil || d == nil {
		t.Fatalf("week: %v %v", d, err)
	}
	var v int
	var table string
	if err := d.r.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&v); err != nil || v != len(weekSchema) {
		t.Fatalf("schema step %d, %v", v, err)
	}
	if err := d.r.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE name = 'series_block'`).Scan(&table); err != nil || !strings.Contains(table, "PRIMARY KEY (step, start, kid, seg)") {
		t.Fatalf("the key of the blocks: %s, %v", table, err)
	}
	var n int
	if err := d.r.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE name LIKE 'series_block%'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d tables of blocks after the conversion, %v", n, err)
	}

	// Every read gives what the blocks of the old file say.
	type serie struct{ kind, key string }
	bySerie := map[serie][]oldBlock{}
	for _, b := range blocks {
		bySerie[serie{b.kind, b.key}] = append(bySerie[serie{b.kind, b.key}], b)
	}
	var all []SeriesBlock
	for s, own := range bySerie {
		got, err := h.GetSeries(ctx, s.kind, s.key, begin.Unix(), begin.Unix()+72*3600)
		if err != nil {
			t.Fatal(err)
		}
		slices.SortFunc(own, func(a, b oldBlock) int {
			if a.start != b.start {
				return int(a.start - b.start)
			}
			if a.sg != b.sg {
				return int(a.sg - b.sg)
			}
			return int(a.step - b.step)
		})
		if len(got) != len(own) {
			t.Fatalf("%v: %d blocks, %d in the old file", s, len(got), len(own))
		}
		for i := range own {
			if got[i].Start != own[i].start || int64(got[i].Step) != own[i].step || !bytes.Equal(got[i].Data, own[i].data) {
				t.Fatalf("%v block %d: %+v, the old file had %+v", s, i, got[i], own[i])
			}
		}
		for _, step := range []int32{15, 60, 300} {
			slices, err := h.SeriesSlices(ctx, s.kind, s.key, step, begin.Unix(), begin.Unix()+72*3600)
			if err != nil {
				t.Fatal(err)
			}
			want := 0
			for _, b := range own {
				if b.step == int64(step) {
					want++
				}
			}
			if len(slices) != want {
				t.Errorf("%v step %d: %d slices, %d in the old file", s, step, len(slices), want)
			}
		}
		all = append(all, got...)
	}
	keys, err := h.SeriesKeys(ctx, "end", begin.Unix(), begin.Unix()+3600)
	if err != nil || len(keys) != 7 {
		t.Errorf("keys %v, %v", keys, err)
	}
	// A kind at once: the first slice has one run, the second two.
	if got, err := h.SeriesBlocks(ctx, "topic_end", 300, begin.Unix(), begin.Unix()+86400); err != nil || len(got) != 5*3 || got[0].Key != "t0" || got[2].Key != "t0" || got[3].Key != "t1" {
		t.Errorf("blocks of a kind: %d, %v", len(got), err)
	}
	if len(all) != len(blocks) {
		t.Errorf("%d blocks read, %d in the old file", len(all), len(blocks))
	}

	// Once converted, the file opens as any other: nothing is converted again.
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.QueryRow(`SELECT COUNT(*) FROM series_block`).Scan(&n); err != nil || n != len(blocks) {
		t.Errorf("%d blocks in the file, %d before: %v", n, len(blocks), err)
	}
}

// A conversion that fails or is cut half way leaves the file as it was, at its old step: the next opening
// converts it whole. The conversion is one transaction of Migrate, with the change of the step.
func TestAConversionThatFailsLeavesTheOldFileAndIsTakenAgain(t *testing.T) {
	ctx := context.Background()
	begin := time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC)
	dir, path, blocks := oldWeekFile(t, begin)

	// The step by time of the schema, cut after its copy of the blocks: the table of the old key is dropped, the new
	// one is filled, and then the statement that follows fails: the whole step is rolled back.
	broken := slices.Clone(weekSchema)
	broken[bytimeStep] += `; INSERT INTO a_table_that_does_not_exist VALUES (1);`
	db, err := OpenDB(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db, broken); err == nil {
		t.Fatal("a broken step went through")
	}
	var v, n int
	var table string
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil || v != bytimeStep {
		t.Fatalf("after the failure the file is at step %d, %v", v, err)
	}
	if err := db.QueryRow(`SELECT sql FROM sqlite_master WHERE name = 'series_block'`).Scan(&table); err != nil || !strings.Contains(table, "PRIMARY KEY (kid, step, start, seg)") {
		t.Fatalf("after the failure the key is %s, %v", table, err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name LIKE 'series_block%'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d tables of blocks after the failure, %v", n, err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM series_block`).Scan(&n); err != nil || n != len(blocks) {
		t.Fatalf("%d blocks after the failure, %d before: %v", n, len(blocks), err)
	}
	db.Close()

	h, err := OpenHistory(ctx, dir, "c", clock.NewManual(begin.Add(time.Hour)), config.Retention{})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	d, err := h.week(ctx, WeekOf(begin.UnixMilli()), false)
	if err != nil || d == nil {
		t.Fatalf("week: %v %v", d, err)
	}
	if err := d.r.QueryRowContext(ctx, `SELECT COUNT(*) FROM series_block`).Scan(&n); err != nil || n != len(blocks) {
		t.Errorf("%d blocks after the second opening, %d before: %v", n, len(blocks), err)
	}
	if err := d.r.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE name = 'series_block'`).Scan(&table); err != nil || !strings.Contains(table, "PRIMARY KEY (step, start, kid, seg)") {
		t.Errorf("the key after the second opening: %s, %v", table, err)
	}
}

// A kind is read whole in one pass over the step: the blocks of the other kinds at that step, whose series ids lie
// between those of the kind, are not given; the blocks of a key come in start and segment order.
func TestAKindReadWholeSkipsTheOthersOfItsStep(t *testing.T) {
	e := newHEnv(t)
	start := hist0.Unix() - hist0.Unix()%3600
	put := func(kind, key string, hour int64, data byte) {
		t.Helper()
		if err := e.h.PutSeries(e.ctx, kind, []SeriesBlock{{Key: key, Start: start + hour*3600, Step: 60, Data: []byte{data}}}); err != nil {
			t.Fatal(err)
		}
	}
	put("end", "k1", 0, 1) // ids 1, 2, 3: the commit lies between the two ends
	put("commit", "g|k1", 0, 9)
	put("end", "k2", 0, 2)
	put("end", "k2", 1, 3)
	put("end", "k1", 1, 4)
	put("commit", "g|k1", 1, 9)
	var got []string
	err := e.h.EachSeriesBlock(e.ctx, "end", 60, start, start+2*3600, func(b SeriesBlock) error {
		got = append(got, fmt.Sprintf("%s/%d/%d", b.Key, b.Start-start, b.Data[0]))
		return nil
	})
	slices.Sort(got) // the keys come in no order of their own
	want := []string{"k1/0/1", "k1/3600/4", "k2/0/2", "k2/3600/3"}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("blocks %v, %v; want %v", got, err, want)
	}
	// A key's blocks stay in time order whatever the others do.
	var k1 []int64
	e.h.EachSeriesBlock(e.ctx, "end", 60, start, start+2*3600, func(b SeriesBlock) error {
		if b.Key == "k1" {
			k1 = append(k1, b.Start)
		}
		return nil
	})
	if !slices.IsSorted(k1) || len(k1) != 2 {
		t.Errorf("the blocks of a key: %v", k1)
	}
}

// A conversion whose caller leaves (a screen quitted, a read bounded in time) goes to its end all the same: the
// work is not undone, and the next opening finds the converted file.
func TestAConversionWhoseCallerIsCancelledGoesToItsEnd(t *testing.T) {
	begin := time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC)
	_, path, blocks := oldWeekFile(t, begin)
	// The history opens on a directory with no week, and the old file arrives after: the opening of the history
	// does not convert it, the read below does.
	empty := t.TempDir()
	h, err := OpenHistory(context.Background(), empty, "c", clock.NewManual(begin.Add(time.Hour)), config.Retention{})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if err := os.Rename(path, filepath.Join(h.Dir(), filepath.Base(path))); err != nil {
		t.Fatal(err)
	}
	if err := h.scanWeeks(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // the caller is gone before the conversion begins, and the conversion cannot tell it from later
	d, err := h.week(ctx, WeekOf(begin.UnixMilli()), false)
	if err != nil || d == nil {
		t.Fatalf("week: %v %v", d, err)
	}
	var v, n int
	if err := d.r.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil || v != len(weekSchema) {
		t.Fatalf("schema step %d, %v", v, err)
	}
	if err := d.r.QueryRow(`SELECT COUNT(*) FROM series_block`).Scan(&n); err != nil || n != len(blocks) {
		t.Fatalf("%d blocks after the conversion, %d before: %v (%s)", n, len(blocks), err, path)
	}
}

// A closed week that was compacted under the old key is converted into a file with free pages: it loses the mark
// of the compaction, and the next one takes it again.
func TestAWeekCompactedBeforeItsConversionIsCompactedAgain(t *testing.T) {
	ctx := context.Background()
	begin := time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC)
	_, path, _ := oldWeekFile(t, begin)
	db, err := OpenDB(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO meta(key, value) VALUES ('compacted', '1'), ('kept', 'x')`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	empty := t.TempDir()
	h, err := OpenHistory(ctx, empty, "c", clock.NewManual(begin.Add(40*24*time.Hour)), config.Retention{})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if err := os.Rename(path, filepath.Join(h.Dir(), filepath.Base(path))); err != nil {
		t.Fatal(err)
	}
	if err := h.scanWeeks(); err != nil {
		t.Fatal(err)
	}
	d, err := h.week(ctx, WeekOf(begin.UnixMilli()), false)
	if err != nil || d == nil {
		t.Fatalf("week: %v %v", d, err)
	}
	var compacted, kept int
	if err := d.r.QueryRowContext(ctx, `SELECT COUNT(*) FROM meta WHERE key = 'compacted'`).Scan(&compacted); err != nil || compacted != 0 {
		t.Errorf("%d marks of compaction after the conversion, %v", compacted, err)
	}
	if err := d.r.QueryRowContext(ctx, `SELECT COUNT(*) FROM meta WHERE key = 'kept'`).Scan(&kept); err != nil || kept != 1 {
		t.Errorf("the other marks of the week: %d, %v", kept, err)
	}
	// Compact takes it again: the mark comes back with the rewrite.
	if err := h.Compact(ctx, begin.Add(40*24*time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err := d.r.QueryRowContext(ctx, `SELECT COUNT(*) FROM meta WHERE key = 'compacted'`).Scan(&compacted); err != nil || compacted != 1 {
		t.Errorf("%d marks of compaction after Compact, %v", compacted, err)
	}
}

// openBlocked opens a history on a week file of the old key and holds the opener of that week, outside
// h.mu, until release is closed. started is closed when the opener is held.
func openBlocked(t *testing.T) (h *History, wk Week, started chan struct{}, release chan struct{}, openings *atomic.Int32) {
	t.Helper()
	begin := time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC)
	dir, _, _ := oldWeekFile(t, begin)
	h, err := OpenHistory(context.Background(), dir, "c", clock.NewManual(begin.Add(24*time.Hour)), config.Retention{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	// OpenHistory opened the latest week already: forget it, so that the readers open it again.
	h.mu.Lock()
	for k, d := range h.weeks {
		d.close()
		delete(h.weeks, k)
	}
	h.mu.Unlock()
	started, release, openings = make(chan struct{}), make(chan struct{}), new(atomic.Int32)
	h.openHook = func(string) {
		if openings.Add(1) == 1 {
			close(started)
		}
		<-release
	}
	return h, WeekOf(begin.UnixMilli()), started, release, openings
}

// Two readers of a week to convert: one opening and one conversion, both get the same database.
func TestTwoReadersOfAWeekToConvertOpenItOnce(t *testing.T) {
	ctx := context.Background()
	h, wk, started, release, openings := openBlocked(t)
	// The opener is held by its hook until the second reader has found the week being opened and is about to wait.
	entered := make(chan struct{})
	h.waitHook = func(string) { close(entered) }
	var wg sync.WaitGroup
	got := make([]*weekDB, 2)
	errs := make([]error, 2)
	read := func(i int) {
		defer wg.Done()
		got[i], errs[i] = h.week(ctx, wk, false)
	}
	wg.Add(1)
	go read(0)
	<-started
	wg.Add(1)
	go read(1)
	<-entered
	close(release)
	wg.Wait()
	for i := range got {
		if errs[i] != nil || got[i] == nil {
			t.Fatalf("reader %d: %v %v", i, got[i], errs[i])
		}
	}
	if got[0] != got[1] {
		t.Fatal("the two readers got two databases")
	}
	if n := openings.Load(); n != 1 {
		t.Fatalf("%d openings, want 1", n)
	}
	var v int
	if err := got[0].r.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&v); err != nil || v != len(weekSchema) {
		t.Fatalf("schema step %d, %v", v, err)
	}
}

// The list of the weeks answers while a week is being converted, and a reader whose context ends gives
// the hand back without cancelling the conversion.
func TestWeekListAnswersDuringAConversionAndAReaderMayLeave(t *testing.T) {
	h, wk, started, release, _ := openBlocked(t)
	ctx := context.Background()
	opener := make(chan error, 1)
	go func() {
		d, err := h.week(ctx, wk, false)
		if err == nil && d == nil {
			err = context.Canceled
		}
		opener <- err
	}()
	<-started
	if l := h.weekList(); len(l) != 1 || l[0].Key != wk.Key {
		t.Fatalf("weekList during the conversion: %v", l)
	}
	if n := len(h.Weeks()); n != 1 {
		t.Fatalf("Weeks during the conversion: %d", n)
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if d, err := h.week(gone, wk, false); d != nil || err != context.Canceled {
		t.Fatalf("a reader that left: %v %v", d, err)
	}
	close(release)
	if err := <-opener; err != nil {
		t.Fatalf("the conversion: %v", err)
	}
	if d, err := h.week(ctx, wk, false); d == nil || err != nil {
		t.Fatalf("after the conversion: %v %v", d, err)
	}
}

// When nothing serializes a reader and the retention (the archive cut): a week deleted during its opening is not
// published (no phantom week in the list), no file is left, and the reader gets "no week".
func TestAWeekDeletedDuringItsOpeningIsNotPublished(t *testing.T) {
	ctx := context.Background()
	h, wk, started, release, _ := openBlocked(t)
	type res struct {
		d   *weekDB
		err error
	}
	out := make(chan res, 1)
	go func() {
		d, err := h.week(ctx, wk, false)
		out <- res{d, err}
	}()
	<-started
	if err := h.deleteWeek(wk); err != nil {
		t.Fatal(err)
	}
	close(release)
	if r := <-out; r.d != nil || r.err != nil {
		t.Fatalf("the reader of a deleted week: %v %v", r.d, r.err)
	}
	if l := h.weekList(); len(l) != 0 {
		t.Fatalf("weekList after the deletion: %v", l)
	}
	h.mu.Lock()
	n := len(h.weeks)
	h.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d weeks held after the deletion", n)
	}
	files, _ := filepath.Glob(filepath.Join(h.dir, wk.Key+".db*"))
	if len(files) != 0 {
		t.Fatalf("files left: %v", files)
	}
}

// Close during the opening of a week: the opener closes the database it opened and says so, nothing is held;
// a later call opens the week again (a closed history is not final: the files are only closed).
func TestCloseDuringAnOpeningLeavesNothingOpenAndALaterCallOpensAgain(t *testing.T) {
	ctx := context.Background()
	h, wk, started, release, _ := openBlocked(t)
	out := make(chan error, 1)
	go func() {
		_, err := h.week(ctx, wk, false)
		out <- err
	}()
	<-started
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-out; err == nil || !strings.Contains(err.Error(), "history closed") {
		t.Fatalf("the opener of a week closed under it: %v", err)
	}
	h.mu.Lock()
	n := len(h.weeks)
	h.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d weeks held after Close", n)
	}
	h.openHook = nil
	if d, err := h.week(ctx, wk, false); err != nil || d == nil {
		t.Fatalf("the week opened again after Close: %v %v", d, err)
	}
}
