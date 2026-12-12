package collector

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"koncierge/internal/series"
	"koncierge/internal/store"
)

// withLog gives the rig a collector that writes its log in the buffer returned.
func (r *rig) withLog() *bytes.Buffer {
	var logs bytes.Buffer
	r.coll = New(r.cfg, r.sim, r.hist, Options{Clock: r.clk, Log: slog.New(slog.NewTextHandler(&logs, nil))})
	return &logs
}

// blockComingWeek makes the file of a coming week unreachable, as a disk without room refuses a file, and feeds the
// buffers with a block of that week: the next flush fails on it.
func (r *rig) blockComingWeek() (blocked string) {
	r.t.Helper()
	coming := r.clk.Now().Add(14 * 24 * time.Hour)
	blocked = filepath.Join(r.hist.Dir(), store.WeekOf(coming.UnixMilli()).Key+".db")
	if err := os.Mkdir(blocked, 0o750); err != nil {
		r.t.Fatal(err)
	}
	from := series.SpanStart(coming.Unix(), spanHour)
	r.coll.bufMu.Lock()
	r.coll.fineEnd.Add("t/0", from, 1)
	r.coll.fineEnd.Add("t/0", from+spanHour, 2)
	r.coll.bufMu.Unlock()
	return blocked
}

func (r *rig) cycle() {
	r.t.Helper()
	r.clk.Advance(15 * time.Second)
	r.coll.CollectOffsets(r.ctx)
}

// While the history takes no write, the offsets cycle does not encode the series again and again: it tries a
// minuscule write first, and flushes only when that one goes through.
func TestFailedFlushIsProbedBeforeItIsRetried(t *testing.T) {
	r := newRig(t)
	logs := r.withLog()
	r.run(2)
	blocked := r.blockComingWeek()
	r.coll.flush(r.ctx)
	puts := func() int { return strings.Count(logs.String(), "msg=\"put series\"") }
	first := puts()
	if first == 0 || r.coll.Health().StoreError == "" {
		t.Fatalf("the flush did not fail (%d puts)", first)
	}

	probes, probeErr := 0, errors.New("database or disk is full")
	r.coll.probe = func(context.Context) error { probes++; return probeErr }
	for range 4 {
		r.cycle()
	}
	if n := puts(); n != first {
		t.Errorf("%d flush(es) tried while the probe fails, want none", n-first)
	}
	if probes != 4 {
		t.Errorf("%d probes in 4 cycles", probes)
	}
	if h := r.coll.Health(); h.StoreError == "" {
		t.Errorf("the problem fell while nothing was written: %+v", h)
	}

	// The probe goes through (the file of the week is still out of reach): the flush is tried again.
	r.coll.probe = r.hist.Probe
	r.cycle()
	if n := puts(); n == first {
		t.Error("the probe went through and the flush was not tried")
	}

	if err := os.Remove(blocked); err != nil {
		t.Fatal(err)
	}
	r.cycle()
	if h := r.coll.Health(); h.StoreError != "" {
		t.Errorf("the disk has room: %+v", h)
	}
}

// When only the end marks fail, the retry writes the marks and leaves the series alone: they stay dirty, for the
// flush of five minutes.
func TestFailedMarksAloneAreRetriedAlone(t *testing.T) {
	r := newRig(t)
	r.run(2)
	marks, marksErr := 0, errors.New("marks refused")
	r.coll.putMarks = func(context.Context, []byte) error { marks++; return marksErr }
	r.coll.flush(r.ctx)
	if marks != 1 || r.coll.Health().StoreError == "" {
		t.Fatalf("the marks did not fail: %d, %+v", marks, r.coll.Health())
	}
	dirty := func() int {
		r.coll.bufMu.Lock()
		defer r.coll.bufMu.Unlock()
		return len(r.coll.fineEnd.Dirty())
	}
	dirty() // what the flush above left, if anything
	r.cycle()
	if marks != 2 {
		t.Errorf("the marks were tried %d times, want 2", marks)
	}
	if dirty() == 0 {
		t.Error("the retry of the marks wrote the series again")
	}
	marksErr = nil
	r.cycle()
	if h := r.coll.Health(); h.StoreError != "" || marks != 3 {
		t.Errorf("the marks go through: %d, %+v", marks, h)
	}
}

// A purge that fails is tried again at the next maintenance, then the wait doubles at each failure up to the hour,
// and a success brings back the hour.
func TestFailedPruneWaitsLongerEachTime(t *testing.T) {
	r := newRig(t)
	logs := r.withLog()
	old := r.clk.Now().Add(-5 * time.Hour).Unix()
	if err := r.hist.PutSeries(r.ctx, KindEnd, []store.SeriesBlock{{Key: "t/0", Start: old, Step: r.coll.fineEnd.Step(), Data: []byte{1}}}); err != nil {
		t.Fatal(err)
	}
	if err := r.hist.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(r.hist.Dir(), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(r.hist.Dir(), 0o750) })
	attempts := func() int { return strings.Count(logs.String(), "retention failed") }
	// Maintenance every five minutes, for 35 minutes: tried at 0, 5, 15 and 35 (waits of 5, 10, 20).
	var at []int
	for m := 0; m <= 35; m += 5 {
		before := attempts()
		r.coll.pruneDue(r.ctx)
		if attempts() > before {
			at = append(at, m)
		}
		r.clk.Advance(flushInterval)
	}
	if fmt.Sprint(at) != "[0 5 15 35]" {
		t.Errorf("attempts at minutes %v, want [0 5 15 35]", at)
	}
	// The wait is capped at the hour.
	r.coll.pruneWait = 40 * time.Minute
	r.coll.lastPrune = r.clk.Now().Add(-time.Hour)
	r.coll.pruneDue(r.ctx)
	if r.coll.pruneWait != time.Hour {
		t.Errorf("the wait after 40 minutes: %v, want the hour", r.coll.pruneWait)
	}
}

// A success brings back the rhythm of the hour.
func TestPruneSuccessResetsTheWait(t *testing.T) {
	r := newRig(t)
	r.coll.pruneWait = 20 * time.Minute
	r.coll.lastPrune = r.clk.Now().Add(-21 * time.Minute)
	r.coll.pruneDue(r.ctx)
	if r.coll.pruneWait != 0 {
		t.Errorf("wait after a success: %v", r.coll.pruneWait)
	}
	// Not due again before the hour.
	r.coll.pruneWait = 0
	last := r.coll.lastPrune
	r.clk.Advance(50 * time.Minute)
	r.coll.pruneDue(r.ctx)
	if !r.coll.lastPrune.Equal(last) {
		t.Error("tried again before the hour")
	}
}

// A capture that fails to be written, the cluster being out of reach too, tells the history as down as the
// others do, and the problem falls when the capture is written again.
func TestFailedRecordFailureTellsTheStorage(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.coll.src = failing{r.sim}
	if err := r.hist.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(r.hist.Dir(), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(r.hist.Dir(), 0o750) })
	failedAt := r.clk.Now().UnixMilli()
	r.coll.CollectTopology(r.ctx)
	if h := r.coll.Health(); h.StoreError == "" || h.StoreErrorSince != failedAt {
		t.Fatalf("the failed capture is not told: %+v, want since %d", h, failedAt)
	}
	r.clk.Advance(15 * time.Second)
	r.coll.CollectTopology(r.ctx)
	if h := r.coll.Health(); h.StoreErrorSince != failedAt {
		t.Errorf("the instant moved: %+v", h)
	}
	if err := os.Chmod(r.hist.Dir(), 0o750); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(15 * time.Second)
	r.coll.CollectTopology(r.ctx)
	if h := r.coll.Health(); h.StoreError != "" {
		t.Errorf("the capture is written and the problem stays: %+v", h)
	}
}

// The health says that the refusal is a full disk, by the error and not by its text.
func TestStoreErrorSaysTheDiskIsFull(t *testing.T) {
	r := newRig(t)
	r.run(2)
	full := fmt.Errorf("put marks: %w", &os.PathError{Op: "write", Path: "marks.db", Err: syscall.ENOSPC})
	r.coll.putMarks = func(context.Context, []byte) error { return full }
	r.coll.flush(r.ctx)
	if h := r.coll.Health(); h.StoreError == "" || !h.StoreDiskFull {
		t.Fatalf("a full disk: %+v", h)
	}
	r.coll.putMarks = func(context.Context, []byte) error { return errors.New("permission denied") }
	r.coll.flush(r.ctx)
	if h := r.coll.Health(); h.StoreError == "" || h.StoreDiskFull {
		t.Errorf("another error: %+v", h)
	}
}
