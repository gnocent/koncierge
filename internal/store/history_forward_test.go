package store

import (
	"context"
	"math"
	"slices"
	"testing"
	"time"
)

// put writes n events at the date ms in the file of its week, as an ingestion
// does: the ids follow the order of the writes.
func (e *henv) put(ms int64, n int) {
	e.t.Helper()
	d, err := e.h.week(e.ctx, WeekOf(ms), true)
	if err != nil {
		e.t.Fatal(err)
	}
	tx, err := d.w.BeginTx(e.ctx, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		if _, err := tx.ExecContext(e.ctx, `INSERT INTO event(ts_lo, ts_hi, type, severity, subject, details_json) VALUES (NULL,?,?,?,?,?)`,
			ms, EvLeaderChanged, SevInfo, "topic/0", `{"from":1,"to":2}`); err != nil {
			e.t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		e.t.Fatal(err)
	}
}

// readAll follows the cursors from the start to the end, in pages of limit.
func (e *henv) readAll(after EventCursor, limit int) (all []Event, pages []int) {
	e.t.Helper()
	for {
		f, err := e.h.EventsAfter(e.ctx, after, limit)
		if err != nil {
			e.t.Fatal(err)
		}
		if len(f.Events) == 0 {
			return all, pages
		}
		if len(f.Events) > limit {
			e.t.Fatalf("a page of %d for a limit of %d", len(f.Events), limit)
		}
		pages = append(pages, len(f.Events))
		all = append(all, f.Events...)
		last := f.Events[len(f.Events)-1]
		after = EventCursor{TS: last.TsHi, ID: last.ID}
	}
}

// The journal is read forward through the weeks and through a capture that wrote
// thousands of events at one date, whatever the size of the page: each event
// once, in the order of (ts_hi, id).
func TestEventsAfterReadsEachEventOnce(t *testing.T) {
	e := newHEnv(t)
	a := hist0.UnixMilli()
	week2 := WeekOf(a).ToMs // Monday 00:00 of the next week
	dates := []struct {
		ms int64
		n  int
	}{{a, 2500}, {a + 60_000, 3}, {week2, 2}, {week2 + 2*86_400_000, 1500}}
	var want int
	for _, d := range dates {
		e.put(d.ms, d.n)
		want += d.n
	}
	if len(e.h.weekList()) != 2 {
		t.Fatalf("%d weeks", len(e.h.weekList()))
	}

	// The reader of the screens gives the same journal, newest first.
	newest, _, err := e.h.Events(e.ctx, 0, week2+10*86_400_000, nil, want+1, nil)
	if err != nil || len(newest) != want {
		t.Fatalf("the journal holds %d events (%v), want %d", len(newest), err, want)
	}
	slices.Reverse(newest)

	for _, limit := range []int{1000, 333, 5000} {
		got, pages := e.readAll(EventCursor{}, limit)
		if len(got) != want {
			t.Fatalf("limit %d: %d events, want %d", limit, len(got), want)
		}
		for i := range got {
			if got[i].ID != newest[i].ID || got[i].TsHi != newest[i].TsHi {
				t.Fatalf("limit %d: event %d is %d@%d, the journal has %d@%d", limit, i, got[i].ID, got[i].TsHi, newest[i].ID, newest[i].TsHi)
			}
		}
		if limit == 1000 && !slices.Equal(pages, []int{1000, 1000, 1000, 1000, 5}) {
			t.Errorf("pages: %v", pages)
		}
		if got[0].Details == nil || string(got[0].Details) != `{"from":1,"to":2}` || got[0].Type != EvLeaderChanged || got[0].Subject != "topic/0" {
			t.Errorf("an event is read bare: %+v", got[0])
		}
	}

	// A page ends inside a date: the next one goes on after the id, not after the date.
	f, err := e.h.EventsAfter(e.ctx, EventCursor{TS: a, ID: 2400}, 150)
	if err != nil || len(f.Events) != 150 || f.Events[0].ID != 2401 || f.Events[99].ID != 2500 || f.Events[100].TsHi != a+60_000 {
		t.Errorf("inside a date: %d events, first %+v (%v)", len(f.Events), f.Events[0], err)
	}
	// Strictly after: the event of the cursor is not read again, and a date
	// between two events starts at the next one.
	f, _ = e.h.EventsAfter(e.ctx, EventCursor{TS: a + 1}, 1)
	if len(f.Events) != 1 || f.Events[0].TsHi != a+60_000 {
		t.Errorf("between dates: %+v", f.Events)
	}
	last := newest[len(newest)-1]
	if f, _ = e.h.EventsAfter(e.ctx, EventCursor{TS: last.TsHi, ID: last.ID}, 10); len(f.Events) != 0 || f.Gap {
		t.Errorf("after the last event: %+v", f)
	}
	// The first date of a week is not missed.
	f, _ = e.h.EventsAfter(e.ctx, EventCursor{TS: a + 60_000, ID: 2503}, 10)
	if len(f.Events) != 10 || f.Events[0].TsHi != week2 || f.Events[2].TsHi != week2+2*86_400_000 {
		t.Errorf("across the weeks: %d events, %+v", len(f.Events), f.Events)
	}
	// A cursor after an id that no longer exists in its date reads the rest of it.
	if f, _ = e.h.EventsAfter(e.ctx, EventCursor{TS: a, ID: math.MaxInt64}, 1); len(f.Events) != 1 || f.Events[0].TsHi != a+60_000 {
		t.Errorf("after the last id of a date: %+v", f.Events)
	}
}

// Retention takes whole weeks: a cursor in one that is gone is a gap, a quiet
// stretch is not.
func TestEventsAfterSaysWhatRetentionTook(t *testing.T) {
	e := newHEnv(t)
	a := hist0.UnixMilli()
	week2 := WeekOf(a).ToMs
	e.put(a, 3)
	e.put(week2+1000, 2)
	e.put(week2+7*86_400_000+1000, 1) // a third week

	f, _ := e.h.EventsAfter(e.ctx, EventCursor{TS: a, ID: 2}, 10)
	if f.Gap || len(f.Events) != 4 {
		t.Fatalf("every week is there: %+v", f)
	}
	// Past the retention of the topology, the first two weeks go.
	if err := e.h.Retention(e.ctx, week2+40*86_400_000); err != nil {
		t.Fatal(err)
	}
	if got := len(e.h.weekList()); got != 1 {
		t.Fatalf("%d weeks left", got)
	}
	f, err := e.h.EventsAfter(e.ctx, EventCursor{TS: a, ID: 2}, 10)
	if err != nil || !f.Gap || len(f.Events) != 1 || f.Events[0].TsHi != week2+7*86_400_000+1000 {
		t.Errorf("after the loss of its week: %+v (%v)", f, err)
	}
	// A cursor that is already in the week that is left, or at the very start, loses nothing.
	for _, after := range []EventCursor{{}, {TS: week2 + 7*86_400_000 + 1000, ID: 1}, {TS: week2 + 7*86_400_000}} {
		if f, _ = e.h.EventsAfter(e.ctx, after, 10); f.Gap {
			t.Errorf("%+v: a gap where nothing was lost", after)
		}
	}
	// A date in a week that has no file yet, and none after it, is not a gap.
	if f, _ = e.h.EventsAfter(e.ctx, EventCursor{TS: week2 + 30*86_400_000}, 10); f.Gap || len(f.Events) != 0 {
		t.Errorf("in the future: %+v", f)
	}
}

// What a capture wrote is read before the date that says the journal is complete.
func TestEventsAfterSettledFollowsTheCaptures(t *testing.T) {
	e := newHEnv(t)
	at := hist0.UnixMilli()
	if f, _ := e.h.EventsAfter(e.ctx, EventCursor{}, 10); f.Settled != 0 {
		t.Errorf("settled before any capture: %d", f.Settled)
	}
	topo := baseTopo(at)
	e.ingest(topo, CaptureOK)
	second := next(topo, 30*time.Second)
	second.Brokers = second.Brokers[:4] // two brokers leave
	_, evs := e.ingest(second, CaptureOK)
	if len(evs) == 0 {
		t.Fatal("no event from the loss of two brokers")
	}
	f, err := e.h.EventsAfter(e.ctx, EventCursor{}, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if f.Settled != second.At || len(f.Events) != len(evs) {
		t.Fatalf("settled %d (capture at %d), %d events of %d", f.Settled, second.At, len(f.Events), len(evs))
	}
	for i := range evs {
		if f.Events[i].ID != evs[i].ID || f.Events[i].Type != evs[i].Type {
			t.Errorf("event %d: %+v, ingested %+v", i, f.Events[i], evs[i])
		}
	}
	// A failed capture writes an event of its own and does not move the date.
	if err := e.h.RecordFailure(e.ctx, second.At+30_000, context.DeadlineExceeded); err != nil {
		t.Fatal(err)
	}
	f, _ = e.h.EventsAfter(e.ctx, EventCursor{TS: second.At, ID: evs[len(evs)-1].ID}, 1000)
	if f.Settled != second.At || len(f.Events) != 1 || f.Events[0].Type != EvCaptureFailed {
		t.Errorf("after a failure: settled %d, %+v", f.Settled, f.Events)
	}
}
