package store

import (
	"testing"
	"time"
)

// A window across the archive and the weeks; an event whose old state is inside the window but seen after it counts; one
// without ts_lo counts by ts_hi alone.
func TestEventTallyArchiveAndSpan(t *testing.T) {
	e := newHEnv(t)
	_, due := e.oldWeek()
	if err := e.h.Retention(e.ctx, due); err != nil {
		t.Fatal(err)
	}
	from, to := hist0.UnixMilli()-1000, hist0.UnixMilli()+10*60_000
	tl, err := e.h.EventTally(e.ctx, from, to, to, []string{EvTopicCreated})
	if err != nil || tl.ByType[EvTopicCreated] != 1 || tl.BySubject[EvTopicCreated]["fresh"] != 1 || tl.ByType[EvLeaderChanged] != 0 {
		t.Fatalf("archive: %+v %v", tl, err)
	}
	if tl, _ := e.h.EventTally(e.ctx, from, to, to, nil); tl.BySubject != nil {
		t.Errorf("by subject not asked: %+v", tl)
	}
	// Span: seen at t0+10 min, old state last seen at t0+35 days+0 (the capture before).
	t0 := hist0.UnixMilli() + 35*24*time.Hour.Milliseconds() + 2*60_000
	if ok, err := e.h.RecordEvent(e.ctx, EvLeaderChanged, "info", "orders/0", t0-5000, nil); err != nil || !ok {
		t.Fatalf("record: %v %v", ok, err)
	}
	if ok, err := e.h.RecordEvent(e.ctx, EvTopicCreated, "info", "late", 0, nil); err != nil || !ok {
		t.Fatalf("record: %v %v", ok, err)
	}
	// Window ends before the date of the event, its old state is inside: counted only when the reading goes on.
	if tl, _ := e.h.EventTally(e.ctx, t0-10_000, t0-1000, t0-1000, nil); tl.ByType[EvLeaderChanged] != 0 {
		t.Errorf("read only up to the end: %+v", tl)
	}
	tl, err = e.h.EventTally(e.ctx, t0-10_000, t0-1000, t0+60_000, nil)
	if err != nil {
		t.Fatal(err)
	}
	if tl.ByType[EvLeaderChanged] != 1 {
		t.Errorf("span across the end of the window: %+v", tl)
	}
	// ts_lo absent: ts_hi alone, after the window: not counted.
	if tl.ByType[EvTopicCreated] != 0 {
		t.Errorf("an event without ts_lo, after the window: %+v", tl)
	}
	// ts_hi after the window and ts_lo before it, window after the old state: counted from the other side too.
	if tl, _ := e.h.EventTally(e.ctx, t0-3000, t0+60_000, t0+60_000, nil); tl.ByType[EvLeaderChanged] != 1 || tl.ByType[EvTopicCreated] != 1 {
		t.Errorf("ts_hi inside: %+v", tl)
	}
}
