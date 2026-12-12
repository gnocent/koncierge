package store

import (
	"context"
	"slices"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
)

// The copy of a week sorts its whole file: its temporary tables are on disk while it runs, and the writing
// connection is back to memory after it.
func TestTheConversionOfAWeekSortsOnDisk(t *testing.T) {
	ctx := context.Background()
	begin := time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC)
	dir, _, _ := oldWeekFile(t, begin)
	saved := weekSchema
	defer func() { weekSchema = saved }()
	// A last step that writes down what the connection says while the conversion runs.
	weekSchema = append(slices.Clone(saved), `CREATE TABLE probe AS SELECT temp_store AS mode FROM pragma_temp_store;`)
	h, err := OpenHistory(ctx, dir, "c", clock.NewManual(begin.Add(time.Hour)), config.Retention{})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	d, err := h.week(ctx, WeekOf(begin.UnixMilli()), false)
	if err != nil || d == nil {
		t.Fatalf("week: %v %v", d, err)
	}
	var during, after int
	if err := d.w.QueryRowContext(ctx, `SELECT mode FROM probe`).Scan(&during); err != nil || during != 1 {
		t.Errorf("temp_store %d during the conversion (1 is file), %v", during, err)
	}
	if err := d.w.QueryRowContext(ctx, `PRAGMA temp_store`).Scan(&after); err != nil || after != 2 {
		t.Errorf("temp_store %d after the conversion (2 is memory), %v", after, err)
	}
}
