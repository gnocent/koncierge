package store

import (
	"context"
	"slices"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
)

func TestMarksOutliveTheHistory(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	clk := clock.NewManual(time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC))
	h, err := OpenHistory(ctx, dir, "c", clk, config.Retention{})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := h.Marks(ctx); err != nil || got != nil {
		t.Fatalf("before the first write: %v %v", got, err)
	}
	for _, data := range []string{"first", "second"} {
		if err := h.PutMarks(ctx, []byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	h.Close()
	if h, err = OpenHistory(ctx, dir, "c", clk, config.Retention{}); err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if got, err := h.Marks(ctx); err != nil || string(got) != "second" {
		t.Errorf("after a restart: %q %v", got, err)
	}
}

// The probe writes one small row again and again, and says it when the file takes nothing.
func TestProbeWritesAndFails(t *testing.T) {
	e := newHEnv(t)
	for range 3 {
		if err := e.h.Probe(e.ctx); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := e.h.marks.QueryRowContext(e.ctx, `SELECT n FROM probe`).Scan(&n); err != nil || n != 3 {
		t.Errorf("the probe row: %d, %v", n, err)
	}
	if err := e.h.Close(); err != nil {
		t.Fatal(err)
	}
	if err := e.h.Probe(e.ctx); err == nil {
		t.Error("a probe on a closed history went through")
	}
}

// The date of the last sign of life of each group is replaced as a whole, and outlives a restart.
func TestGroupActiveOutlivesARestart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	clk := clock.NewManual(time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC))
	h, err := OpenHistory(ctx, dir, "c", clk, config.Retention{})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := h.GroupActive(ctx); err != nil || len(got) != 0 {
		t.Fatalf("before the first write: %v %v", got, err)
	}
	for _, at := range []map[string]int64{{"a": 1, "gone": 2}, {"a": 5, "b": 7}} {
		if err := h.PutGroupActive(ctx, at); err != nil {
			t.Fatal(err)
		}
	}
	h.Close()
	if h, err = OpenHistory(ctx, dir, "c", clk, config.Retention{}); err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if got, err := h.GroupActive(ctx); err != nil || len(got) != 2 || got["a"] != 5 || got["b"] != 7 {
		t.Errorf("after a restart: %v %v", got, err)
	}
}

// The dates are given back moved forward by the time since the write: the stop of Koncierge is not a day of the group.
func TestGroupActiveSkipsTheTimeSinceTheWrite(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	clk := clock.NewManual(time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC))
	h, err := OpenHistory(ctx, dir, "c", clk, config.Retention{})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.PutGroupActive(ctx, map[string]int64{"a": 1000}); err != nil {
		t.Fatal(err)
	}
	h.Close()
	clk.Advance(4 * time.Minute)
	if h, err = OpenHistory(ctx, dir, "c", clk, config.Retention{}); err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if got, err := h.GroupActive(ctx); err != nil || got["a"] != 1000+4*60_000 {
		t.Errorf("after four minutes: %v %v", got, err)
	}
}

// The last activity of an object is written row by row (only the rows given), outlives a restart, and a row retired is gone.
func TestLastActivityIsWrittenByRowAndOutlivesARestart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	clk := clock.NewManual(time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC))
	h, err := OpenHistory(ctx, dir, "c", clk, config.Retention{})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := h.LastActivity(ctx); err != nil || len(got) != 0 {
		t.Fatalf("before the first write: %v %v", got, err)
	}
	if err := h.PutLastActivity(ctx, []Activity{{"cluster", "", "since", 1000}, {"topic", "orders", "write", 2000}, {"group", "billing", "commit", 3000}}); err != nil {
		t.Fatal(err)
	}
	// Only the rows given are written: the others stay as they were, and a row given replaces its date.
	if err := h.PutLastActivity(ctx, []Activity{{"topic", "orders", "write", 2500}, {"group", "billing", "member", 3500}}); err != nil {
		t.Fatal(err)
	}
	h.Close()
	if h, err = OpenHistory(ctx, dir, "c", clk, config.Retention{}); err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	want := []Activity{{"cluster", "", "since", 1000}, {"group", "billing", "commit", 3000}, {"group", "billing", "member", 3500}, {"topic", "orders", "write", 2500}}
	got, err := h.LastActivity(ctx)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("after a restart: %v %v", got, err)
	}
	if err := h.DeleteLastActivity(ctx, []Activity{{Kind: "group", Name: "billing", What: "commit"}, {Kind: "group", Name: "billing", What: "member"}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.LastActivity(ctx); !slices.Equal(got, []Activity{want[0], want[3]}) {
		t.Errorf("after the retirement: %v", got)
	}
}
