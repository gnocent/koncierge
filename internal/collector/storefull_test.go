package collector

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/series"
	"koncierge/internal/store"
)

// A flush that failed is tried again at the next offsets cycle, not at the flush of five minutes later: the
// problem falls one cycle after the disk has room, the points that the memory kept are written, and the
// problem says since when from the first failure, the same all along.
func TestFailedFlushIsRetriedAtTheNextOffsetsCycle(t *testing.T) {
	r := newRig(t)
	r.run(2)
	if h := r.coll.Health(); h.StoreError != "" || h.StoreErrorSince != 0 {
		t.Fatalf("before: %+v", h)
	}
	// Only the file of a coming week is out of reach, as a disk without room refuses a file.
	coming := r.clk.Now().Add(14 * 24 * time.Hour)
	blocked := filepath.Join(r.hist.Dir(), store.WeekOf(coming.UnixMilli()).Key+".db")
	if err := os.Mkdir(blocked, 0o750); err != nil {
		t.Fatal(err)
	}
	from := series.SpanStart(coming.Unix(), spanHour)
	r.coll.bufMu.Lock()
	r.coll.fineEnd.Add("t/0", from, 1)
	r.coll.fineEnd.Add("t/0", from+spanHour, 2) // closes the first slice
	r.coll.bufMu.Unlock()
	failedAt := r.clk.Now().UnixMilli()
	r.coll.flush(r.ctx)
	if h := r.coll.Health(); h.StoreError == "" || h.StoreErrorSince != failedAt {
		t.Fatalf("a failed write is not told since when: %+v, want since %d", h, failedAt)
	}

	// The disk stays full for a few cycles: the retry fails, and the instant stays the one of the first failure.
	for range 3 {
		r.clk.Advance(15 * time.Second)
		r.coll.CollectOffsets(r.ctx)
		if h := r.coll.Health(); h.StoreError == "" || h.StoreErrorSince != failedAt {
			t.Fatalf("during the failure: %+v, want since %d", h, failedAt)
		}
	}

	if err := os.Remove(blocked); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(15 * time.Second) // one offsets cycle: far less than the flush interval
	r.coll.CollectOffsets(r.ctx)
	if h := r.coll.Health(); h.StoreError != "" || h.StoreErrorSince != 0 {
		t.Errorf("the disk has room and the next cycle did not say it: %+v", h)
	}
	blocks, err := r.hist.GetSeries(r.ctx, KindEnd, "t/0", from, from+spanHour)
	if err != nil {
		t.Fatal(err)
	}
	var starts []int64
	for _, b := range blocks {
		starts = append(starts, b.Start)
	}
	if !slices.Equal(starts, []int64{from, from + spanHour}) {
		t.Errorf("the points kept by the memory: stored %v, want the slices at %d and %d", starts, from, from+spanHour)
	}
}

// A retention that failed is tried again at the next turn of the maintenance, not an hour later, and the log says
// so.
func TestFailedPruneIsRetriedAtTheNextMaintenance(t *testing.T) {
	r := newRig(t)
	var logs bytes.Buffer
	r.coll = New(r.cfg, r.sim, r.hist, Options{Clock: r.clk, Log: slog.New(slog.NewTextHandler(&logs, nil))})
	// A block of the fine series older than its retention (3 h and its slice): the purge deletes it.
	old := r.clk.Now().Add(-5 * time.Hour).Unix()
	step := r.coll.fineEnd.Step()
	if err := r.hist.PutSeries(r.ctx, KindEnd, []store.SeriesBlock{{Key: "t/0", Start: old, Step: step, Data: []byte{1}}}); err != nil {
		t.Fatal(err)
	}
	stored := func() int {
		b, err := r.hist.GetSeries(r.ctx, KindEnd, "t/0", old, old+spanHour)
		if err != nil {
			t.Fatal(err)
		}
		return len(b)
	}
	if stored() != 1 {
		t.Fatal("the old block is not stored")
	}
	// The history cannot be reached: the purge fails.
	if err := r.hist.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(r.hist.Dir(), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(r.hist.Dir(), 0o750) })
	r.coll.pruneDue(r.ctx)
	if !strings.Contains(logs.String(), "tried again") {
		t.Errorf("the log does not say that the purge will be tried again: %s", logs.String())
	}
	// The disk is back; the maintenance comes again, five minutes after: far short of the hour.
	if err := os.Chmod(r.hist.Dir(), 0o750); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(flushInterval)
	r.coll.pruneDue(r.ctx)
	if n := stored(); n != 0 {
		t.Errorf("the purge was not tried again at the next maintenance: %d old block(s) left", n)
	}
}
