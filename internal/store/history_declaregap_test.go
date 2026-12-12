package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

// gapEvents lists the collection_gap events of the history.
func (e *henv) gapEvents() []Event {
	e.t.Helper()
	evs, _, err := e.h.Events(e.ctx, 0, hist0.UnixMilli()+30*24*3_600_000, []string{EvCollectionGap}, 100, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	return evs
}

// DeclareGap tells the gap of the next capture whatever the delay, from the last line stored to it, once.
func TestDeclareGapTellsTheNextCaptureOnceWhateverTheThreshold(t *testing.T) {
	e := newHEnv(t)
	e.h.SetGapOver(time.Hour) // far over the delay of the test
	first := baseTopo(hist0.UnixMilli())
	e.ingest(first, CaptureOK)
	e.ingest(next(first, 30*time.Second), CaptureOK)
	if g := e.gapEvents(); len(g) != 0 {
		t.Fatalf("a gap without the request: %+v", g)
	}
	e.h.DeclareGap()
	third := next(first, 60*time.Second)
	e.ingest(third, CaptureOK)
	e.ingest(next(first, 90*time.Second), CaptureOK)
	g := e.gapEvents()
	if len(g) != 1 {
		t.Fatalf("%d gaps, want exactly one", len(g))
	}
	if g[0].TsLo != first.At+30_000 || g[0].TsHi != third.At {
		t.Errorf("the gap goes from %d to %d, want %d to %d", g[0].TsLo, g[0].TsHi, first.At+30_000, third.At)
	}
}

// A failed capture is a stored line like another: it tells the gap, and the next capture tells none.
func TestDeclareGapIsToldByAFailure(t *testing.T) {
	e := newHEnv(t)
	e.h.SetGapOver(time.Hour)
	first := baseTopo(hist0.UnixMilli())
	e.ingest(first, CaptureOK)
	e.h.DeclareGap()
	if err := e.h.RecordFailure(e.ctx, first.At+20_000, errors.New("down")); err != nil {
		t.Fatal(err)
	}
	e.ingest(next(first, 40*time.Second), CaptureOK)
	g := e.gapEvents()
	if len(g) != 1 || g[0].TsLo != first.At || g[0].TsHi != first.At+20_000 {
		t.Fatalf("gaps %+v, want one from %d to %d", g, first.At, first.At+20_000)
	}
}

// The request is served by a transaction that lands: a write that fails or is refused leaves it for the next.
func TestDeclareGapSurvivesAWriteThatDoesNotLand(t *testing.T) {
	e := newHEnv(t)
	e.h.SetGapOver(time.Hour)
	first := baseTopo(hist0.UnixMilli())
	e.ingest(first, CaptureOK)
	e.h.DeclareGap()

	// Refused before any transaction: the history is suspended.
	e.h.Suspend()
	if _, _, err := e.h.Ingest(e.ctx, next(first, 20*time.Second), CaptureOK, time.Second); !errors.Is(err, ErrSuspended) {
		t.Fatalf("suspended: %v", err)
	}
	e.h.Resume()
	// Fails: the context is over, then the date is older than the last line.
	gone, cancel := context.WithCancel(e.ctx)
	cancel()
	if _, _, err := e.h.Ingest(gone, next(first, 25*time.Second), CaptureOK, time.Second); err == nil {
		t.Fatal("an ingestion with a cancelled context succeeded")
	}
	if err := e.h.RecordFailure(gone, first.At+26_000, errors.New("down")); err == nil {
		t.Fatal("a failure recorded with a cancelled context succeeded")
	}
	if _, _, err := e.h.Ingest(e.ctx, next(first, -time.Second), CaptureOK, time.Second); err == nil {
		t.Fatal("an ingestion older than the last one succeeded")
	}
	if g := e.gapEvents(); len(g) != 0 {
		t.Fatalf("a gap told by writes that did not land: %+v", g)
	}

	later := next(first, 30*time.Second)
	e.ingest(later, CaptureOK)
	e.ingest(next(first, 60*time.Second), CaptureOK)
	g := e.gapEvents()
	if len(g) != 1 || g[0].TsLo != first.At || g[0].TsHi != later.At {
		t.Fatalf("gaps %+v, want one from %d to %d", g, first.At, later.At)
	}
}

// An event written between two captures is no line stored: it does not serve the request.
func TestDeclareGapIsNotServedByAnEvent(t *testing.T) {
	e := newHEnv(t)
	e.h.SetGapOver(time.Hour)
	first := baseTopo(hist0.UnixMilli())
	e.ingest(first, CaptureOK)
	e.h.DeclareGap()
	if _, err := e.h.RecordEvent(e.ctx, EvConnectorFailed, SevWarn, "main/sink", 0, nil); err != nil {
		t.Fatal(err)
	}
	e.ingest(next(first, 30*time.Second), CaptureOK)
	if g := e.gapEvents(); len(g) != 1 {
		t.Fatalf("%d gaps, want one", len(g))
	}
}

// With no line stored before there is nothing to bracket: nothing is written, and the request is gone.
func TestDeclareGapOnAnEmptyHistoryFalls(t *testing.T) {
	e := newHEnv(t)
	e.h.SetGapOver(time.Hour)
	e.h.DeclareGap()
	first := baseTopo(hist0.UnixMilli())
	e.ingest(first, CaptureOK)
	e.ingest(next(first, 30*time.Second), CaptureOK)
	if g := e.gapEvents(); len(g) != 0 {
		t.Fatalf("a gap on an empty history: %+v", g)
	}
}

// Without the request the threshold decides as it did: a late capture tells a gap, a gap of zero tells none.
func TestTheThresholdStillDecidesWithoutTheRequest(t *testing.T) {
	e := newHEnv(t)
	e.h.SetGapOver(time.Minute)
	first := baseTopo(hist0.UnixMilli())
	e.ingest(first, CaptureOK)
	e.ingest(next(first, 30*time.Second), CaptureOK)
	e.ingest(next(first, 5*time.Minute), CaptureOK)
	if g := e.gapEvents(); len(g) != 1 {
		t.Fatalf("%d gaps, want one", len(g))
	}
}
