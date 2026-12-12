package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// The count of the hour and the lines kept by the cap survive a restart; a base of before opens with no line kept;
// a line kept leaves alert_delivery alone.
func TestCapCountAndCappedLinesSurviveARestart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "meta.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db, metaSchema[:len(metaSchema)-1]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO alert_outbox(channel, payload, next_at) VALUES ('webhook', '{}', 5)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	open := func() *Store {
		st, err := Open(ctx, dir, clock.NewManual(time.UnixMilli(3000)))
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	st := open()
	if n, _, err := st.Capped(ctx, "webhook"); err != nil || n != 0 {
		t.Fatalf("a line of before reads kept: %d %v", n, err)
	}
	h := HourStart(3*hourMS + 17)
	if h != 3*hourMS {
		t.Fatal(h)
	}
	for i := 0; i < 3; i++ {
		if err := st.CountSent(ctx, "webhook", h); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.Cap(ctx, 1, 4*hourMS); err != nil {
		t.Fatal(err)
	}
	st.Close()
	st = open()
	defer st.Close()
	if n, err := st.SentInHour(ctx, "webhook", h); err != nil || n != 3 {
		t.Fatalf("count after restart: %d %v", n, err)
	}
	if n, until, err := st.Capped(ctx, "webhook"); err != nil || n != 1 || until != 4*hourMS {
		t.Fatalf("kept: %d %d %v", n, until, err)
	}
	if n, _, _ := st.Capped(ctx, "other"); n != 0 {
		t.Fatal("another channel")
	}
	if err := st.CountSent(ctx, "webhook", h+hourMS); err != nil {
		t.Fatal(err)
	}
	if n, _ := st.SentInHour(ctx, "webhook", h); n != 0 {
		t.Fatalf("an hour gone is forgotten: %d", n)
	}
	if n := countRows(t, st, `SELECT count(*) FROM alert_delivery`); n != 0 {
		t.Fatal(n)
	}
}
