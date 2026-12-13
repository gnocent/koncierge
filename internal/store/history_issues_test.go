package store

import (
	"testing"
	"time"
)

const hr = int64(time.Hour / time.Millisecond)

func levelsOf(t *testing.T, e *henv, from, to int64, slots int) []IssueSlot {
	t.Helper()
	got, err := e.h.IssueLevels(e.ctx, from, to, slots)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func wantLevels(t *testing.T, got []IssueSlot, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%d slots, want %d: %v", len(got), len(want), got)
	}
	for i, w := range want {
		if got[i].Level != w {
			t.Errorf("slot %d: %q, want %q (%v)", i, got[i].Level, w, got)
		}
	}
}

func (e *henv) mustDo(err error) {
	e.t.Helper()
	if err != nil {
		e.t.Fatal(err)
	}
}

func TestIssueOpenCloseAndLevelChange(t *testing.T) {
	e := newHEnv(t)
	t0 := hist0.UnixMilli()
	e.mustDo(e.h.OpenIssue(e.ctx, "a", "lag", IssueLow, t0+hr))
	e.mustDo(e.h.OpenIssue(e.ctx, "a", "lag", IssueLow, t0+2*hr)) // same level: unchanged
	e.mustDo(e.h.OpenIssue(e.ctx, "a", "lag", IssueHigh, t0+3*hr))
	open, err := e.h.OpenIssues(e.ctx)
	e.mustDo(err)
	if len(open) != 1 || open[0].Level != IssueHigh || open[0].OpenedMs != t0+3*hr {
		t.Fatalf("open: %+v", open)
	}
	e.mustDo(e.h.CloseIssue(e.ctx, "a", t0+4*hr))
	e.mustDo(e.h.CloseIssue(e.ctx, "unknown", t0+4*hr))
	if open, _ = e.h.OpenIssues(e.ctx); len(open) != 0 {
		t.Fatalf("still open: %+v", open)
	}
	// hours 0..5 of the day, one slot per hour
	wantLevels(t, levelsOf(t, e, t0, t0+6*hr, 6), "", IssueLow, IssueLow, IssueHigh, "", "")
}

func TestIssueWorstLevelOverlapsAndPartialSlot(t *testing.T) {
	e := newHEnv(t)
	t0 := hist0.UnixMilli()
	e.mustDo(e.h.OpenIssue(e.ctx, "a", "k", IssueLow, t0))
	e.mustDo(e.h.OpenIssue(e.ctx, "b", "k", IssueMedium, t0+30*60_000))
	e.mustDo(e.h.OpenIssue(e.ctx, "c", "k", IssueUnreachable, t0+90*60_000))
	e.mustDo(e.h.CloseIssue(e.ctx, "c", t0+100*60_000)) // partial slot 1: only the last 10 min
	e.mustDo(e.h.CloseIssue(e.ctx, "a", t0+2*hr))
	// b is still open: it lasts up to the end of the window.
	wantLevels(t, levelsOf(t, e, t0, t0+3*hr, 3), IssueMedium, IssueUnreachable, IssueMedium)
	// a high interval beats unreachable's absence and the order high > medium > low holds.
	e.mustDo(e.h.OpenIssue(e.ctx, "d", "k", IssueHigh, t0+2*hr))
	wantLevels(t, levelsOf(t, e, t0, t0+3*hr, 3), IssueMedium, IssueUnreachable, IssueHigh)
}

func noHistoryOf(got []IssueSlot) []bool {
	out := make([]bool, len(got))
	for i, s := range got {
		out[i] = s.NoHistory
	}
	return out
}

func wantNoHistory(t *testing.T, got []IssueSlot, want ...bool) {
	t.Helper()
	g := noHistoryOf(got)
	if len(g) != len(want) {
		t.Fatalf("%d slots, want %d", len(g), len(want))
	}
	for i := range want {
		if g[i] != want[i] {
			t.Errorf("slot %d: NoHistory %v, want %v (%v)", i, g[i], want[i], g)
		}
	}
}

// Before the mark of the start of the tracking (first pass), a slot is without history, whatever the files hold;
// after it, a quiet slot is quiet. Adapted in v35 from TestIssueNoHistoryBeforeFirstFileAndFirstInterval, which
// took the oldest file or the first interval for the start of the tracking.
func TestIssueNoHistoryBeforeTrackingMark(t *testing.T) {
	e := newHEnv(t)
	t0 := hist0.UnixMilli()
	wk := WeekOf(t0)
	got := levelsOf(t, e, wk.FromMs, wk.FromMs+hr, 1)
	if !got[0].NoHistory {
		t.Fatalf("no mark at all: %v", got)
	}
	e.mustDo(e.h.MarkIssueRun(e.ctx, 0, t0))
	got = levelsOf(t, e, t0-2*hr, t0+2*hr, 4)
	wantNoHistory(t, got, true, true, false, false)
}

// Files older than the mark (an installation updated to this version) do not make the days before it quiet.
func TestIssueNoHistoryFilesOlderThanTheMark(t *testing.T) {
	e := newHEnv(t)
	t0 := hist0.UnixMilli()
	prev := WeekOf(WeekOf(t0).FromMs - 1) // an earlier week, its file exists but knows nothing of the intervals
	if _, err := e.h.week(e.ctx, prev, true); err != nil {
		t.Fatal(err)
	}
	e.mustDo(e.h.MarkIssueRun(e.ctx, 0, t0))
	got := levelsOf(t, e, prev.FromMs, t0+hr, 8)
	for i, s := range got[:7] {
		if !s.NoHistory {
			t.Errorf("slot %d should have no history: %v", i, got)
		}
	}
	if got[7].NoHistory {
		t.Errorf("the last slot is after the mark: %v", got)
	}
}

// A fresh installation started on a Thursday: Monday to Thursday are without history, not quiet.
func TestIssueNoHistoryFreshInstallOnAThursday(t *testing.T) {
	e := newHEnv(t)
	wk := WeekOf(hist0.UnixMilli())
	thu := wk.FromMs + 3*24*hr + 8*hr
	e.mustDo(e.h.MarkIssueRun(e.ctx, 0, thu))
	e.mustDo(e.h.OpenIssue(e.ctx, "a", "k", IssueLow, thu+hr))
	// one slot per day, Monday to Sunday
	wantNoHistory(t, levelsOf(t, e, wk.FromMs, wk.ToMs, 7), true, true, true, false, false, false, false)
	// the marks survive a restart
	e.reopen()
	wantNoHistory(t, levelsOf(t, e, wk.FromMs, wk.ToMs, 7), true, true, true, false, false, false, false)
}

// A stretch when the process was stopped is without history too.
func TestIssueNoHistoryDuringAGap(t *testing.T) {
	e := newHEnv(t)
	t0 := hist0.UnixMilli()
	e.mustDo(e.h.MarkIssueRun(e.ctx, 0, t0))
	e.mustDo(e.h.MarkIssueRun(e.ctx, t0+2*hr, t0+5*hr)) // down from +2h to +5h
	wantNoHistory(t, levelsOf(t, e, t0, t0+6*hr, 6), false, false, true, true, true, false)
}

func TestIssueOpenCrossesWeekBoundary(t *testing.T) {
	e := newHEnv(t)
	wk := WeekOf(hist0.UnixMilli())
	b := wk.ToMs
	e.mustDo(e.h.OpenIssue(e.ctx, "a", "k", IssueHigh, b-2*hr))
	e.mustDo(e.h.OpenIssue(e.ctx, "m", "k", IssueLow, b-hr))
	// the first write of the next week carries the open rows
	e.mustDo(e.h.CloseIssue(e.ctx, "m", b+hr))
	open, err := e.h.OpenIssues(e.ctx)
	e.mustDo(err)
	if len(open) != 1 || open[0].Key != "a" || open[0].OpenedMs != b {
		t.Fatalf("open after the boundary: %+v", open)
	}
	e.mustDo(e.h.CloseIssue(e.ctx, "a", b+3*hr))
	// one reading over two files: 4 slots of 1 h from b-2h
	wantLevels(t, levelsOf(t, e, b-2*hr, b+2*hr, 4), IssueHigh, IssueHigh, IssueHigh, IssueHigh)
	wantLevels(t, levelsOf(t, e, b+2*hr, b+4*hr, 2), IssueHigh, "")
	e.reopen()
	open, _ = e.h.OpenIssues(e.ctx)
	if len(open) != 0 {
		t.Fatalf("after restart: %+v", open)
	}
}

func TestIssueGapOfWeeksIsNotCarried(t *testing.T) {
	e := newHEnv(t)
	b := WeekOf(hist0.UnixMilli()).ToMs
	e.mustDo(e.h.OpenIssue(e.ctx, "a", "k", IssueHigh, b-hr))
	e.mustDo(e.h.OpenIssue(e.ctx, "z", "k", IssueLow, b+14*24*hr)) // two weeks later
	open, _ := e.h.OpenIssues(e.ctx)
	if len(open) != 1 || open[0].Key != "z" {
		t.Fatalf("open: %+v", open)
	}
	wantLevels(t, levelsOf(t, e, b-hr, b+2*hr, 3), IssueHigh, "", "")
}

func TestIssueCloseAllOpen(t *testing.T) {
	e := newHEnv(t)
	t0 := hist0.UnixMilli()
	e.mustDo(e.h.OpenIssue(e.ctx, "a", "k", IssueHigh, t0))
	e.mustDo(e.h.OpenIssue(e.ctx, "b", "k", IssueLow, t0+hr))
	e.mustDo(e.h.CloseAllOpen(e.ctx, t0+2*hr))
	if open, _ := e.h.OpenIssues(e.ctx); len(open) != 0 {
		t.Fatalf("open: %+v", open)
	}
	wantLevels(t, levelsOf(t, e, t0, t0+4*hr, 4), IssueHigh, IssueHigh, "", "")
}

// Scenario A: the captures created the file of the next week before the restart. What the stop left open is
// closed at the last pass known, and is not reopened by the carry.
func TestIssueRestartAfterTheNextWeekFileExists(t *testing.T) {
	e := newHEnv(t)
	b := WeekOf(hist0.UnixMilli()).ToMs
	e.mustDo(e.h.OpenIssue(e.ctx, "p", "k", IssueHigh, b-4*hr))
	if _, err := e.h.week(e.ctx, WeekOf(b), true); err != nil { // a capture of the new week
		t.Fatal(err)
	}
	e.reopen()
	open, err := e.h.OpenIssues(e.ctx)
	e.mustDo(err)
	if len(open) != 1 || open[0].Key != "p" {
		t.Fatalf("open before the restart closes it: %+v", open)
	}
	e.mustDo(e.h.CloseAllOpen(e.ctx, b-hr)) // the last pass known
	e.mustDo(e.h.CarryIssues(e.ctx, b+8*hr))
	if open, _ = e.h.OpenIssues(e.ctx); len(open) != 0 {
		t.Fatalf("still open: %+v", open)
	}
	wantLevels(t, levelsOf(t, e, b-4*hr, b+9*hr, 13), IssueHigh, IssueHigh, IssueHigh, "", "", "", "", "", "", "", "", "", "")
}

// Scenario B: a problem stable across the boundary is carried at the first pass of the new week, with nothing
// else changing, and the line of the old week is closed.
func TestIssueStableProblemIsCarriedWithoutAnyChange(t *testing.T) {
	e := newHEnv(t)
	b := WeekOf(hist0.UnixMilli()).ToMs
	e.mustDo(e.h.OpenIssue(e.ctx, "p", "k", IssueHigh, b-2*hr))
	e.mustDo(e.h.CarryIssues(e.ctx, b+hr))
	open, err := e.h.OpenIssues(e.ctx)
	e.mustDo(err)
	if len(open) != 1 || open[0].OpenedMs != b {
		t.Fatalf("open: %+v", open)
	}
	old, err := e.h.week(e.ctx, WeekOf(b-1), false)
	e.mustDo(err)
	if rows, _ := readIssues(e.ctx, old.r, `closed_ms IS NULL`); len(rows) != 0 {
		t.Fatalf("the old week keeps an open line: %+v", rows)
	}
	e.mustDo(e.h.CarryIssues(e.ctx, b+2*hr)) // again: nothing changes
	e.mustDo(e.h.CloseIssue(e.ctx, "p", b+3*hr))
	wantLevels(t, levelsOf(t, e, b-2*hr, b+4*hr, 6), IssueHigh, IssueHigh, IssueHigh, IssueHigh, IssueHigh, "")
}

// With kinds, only the intervals of those kinds colour a slot; without, all do.
func TestIssueLevelsKindFilter(t *testing.T) {
	e := newHEnv(t)
	t0 := hist0.UnixMilli()
	e.mustDo(e.h.OpenIssue(e.ctx, "x", "exposed_machine", IssueMedium, t0))
	e.mustDo(e.h.CloseIssue(e.ctx, "x", t0+hr))
	e.mustDo(e.h.OpenIssue(e.ctx, "b", "broker_lost", IssueHigh, t0+2*hr))
	e.mustDo(e.h.CloseIssue(e.ctx, "b", t0+3*hr))
	wantLevels(t, levelsOf(t, e, t0, t0+4*hr, 4), IssueMedium, "", IssueHigh, "")
	got, err := e.h.IssueLevels(e.ctx, t0, t0+4*hr, 4, "broker_lost")
	e.mustDo(err)
	wantLevels(t, got, "", "", IssueHigh, "")
}
