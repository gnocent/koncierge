package store

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
)

// The blocks classed by time cost a seek per slice to read one series, where the key by series read a range:
// a curve of 7 days must not cost much more than it did. Both layouts are in one file, the old one rebuilt from
// the new, and the same curves are read from each; the bound is wide (the machine is shared), the figures are logged.
func TestACurveOfSevenDaysCostsAboutWhatItDid(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a week of blocks")
	}
	ctx := context.Background()
	monday := time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC)
	h, err := OpenHistory(ctx, t.TempDir(), "c", clock.NewManual(monday.Add(7*24*time.Hour-time.Hour)), config.Retention{})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	const keys, hours = 300, 7 * 24
	data := bytes.Repeat([]byte{5}, 190) // the size of a block of a minute
	var blocks []SeriesBlock
	for k := range keys {
		for hr := range hours {
			blocks = append(blocks, SeriesBlock{Key: fmt.Sprintf("topic%d/%d", k/3, k%3), Start: monday.Unix() + int64(hr)*3600, Step: 60, Data: data})
		}
	}
	if err := h.PutSeries(ctx, "end", blocks); err != nil {
		t.Fatal(err)
	}
	d, err := h.week(ctx, WeekOf(monday.UnixMilli()), false)
	if err != nil || d == nil {
		t.Fatalf("week: %v %v", d, err)
	}
	// The old layout, from the new one.
	if _, err := d.w.ExecContext(ctx, `CREATE TABLE old_block (kid INTEGER NOT NULL, step INTEGER NOT NULL, start INTEGER NOT NULL,
		seg INTEGER NOT NULL, data BLOB NOT NULL, PRIMARY KEY (kid, step, start, seg)) WITHOUT ROWID;
		INSERT INTO old_block SELECT kid, step, start, seg, data FROM series_block`); err != nil {
		t.Fatal(err)
	}
	from, to := monday.Unix(), monday.Unix()+7*24*3600
	readOld := func(key string) int {
		n := 0
		err := queryRows(ctx, d.r, `SELECT b.start, b.data FROM series_key k JOIN old_block b ON b.kid = k.id
			WHERE k.kind = ? AND k.key = ? AND b.step = ? AND b.start >= ? AND b.start <= ? ORDER BY b.start, b.seg`,
			[]any{"end", key, 60, from, to}, func(r *sql.Rows) error {
				var start int64
				var b []byte
				n++
				return r.Scan(&start, &b)
			})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	readNew := func(key string) int {
		got, err := h.SeriesSlices(ctx, "end", key, 60, from, to)
		if err != nil {
			t.Fatal(err)
		}
		return len(got)
	}
	time3 := func(read func(string) int) time.Duration {
		best := time.Duration(1 << 62)
		for range 3 {
			begin := time.Now()
			for k := range keys {
				if n := read(fmt.Sprintf("topic%d/%d", k/3, k%3)); n != hours {
					t.Fatalf("%d blocks of a curve, want %d", n, hours)
				}
			}
			best = min(best, time.Since(begin))
		}
		return best / keys
	}
	old, now := time3(readOld), time3(readNew)
	t.Logf("a curve of 7 days at a step of a minute (%d blocks): %s before, %s now", hours, old, now)
	if now > 20*old+5*time.Millisecond {
		t.Errorf("a curve of 7 days takes %s, it took %s", now, old)
	}
}

// The list of the slices of a file is kept between reads: a write or a purge of blocks makes the next read see it.
func TestSlicesReadAgainAfterAWriteOrAPurge(t *testing.T) {
	e := newHEnv(t)
	monday := WeekOf(hist0.UnixMilli()).FromMs / 1000
	put := func(hour int64) {
		t.Helper()
		if err := e.h.PutSeries(e.ctx, "end", []SeriesBlock{{Key: "k", Start: monday + hour*3600, Step: 60, Data: []byte{byte(hour)}}}); err != nil {
			t.Fatal(err)
		}
	}
	read := func() int {
		t.Helper()
		got, err := e.h.SeriesSlices(e.ctx, "end", "k", 60, monday, monday+10*3600)
		if err != nil {
			t.Fatal(err)
		}
		return len(got)
	}
	put(1)
	put(2)
	if n := read(); n != 2 {
		t.Fatalf("%d slices, want 2", n)
	}
	put(3) // the list of the step is held now
	if n := read(); n != 3 {
		t.Errorf("%d slices after a write, want 3", n)
	}
	if _, err := e.h.PruneSeries(e.ctx, "end", 60, monday+2*3600); err != nil {
		t.Fatal(err)
	}
	if n := read(); n != 2 {
		t.Errorf("%d slices after a purge, want 2", n)
	}
}
