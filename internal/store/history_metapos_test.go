package store

import (
	"errors"
	"testing"
	"time"
)

// metaResume is what a restart reads: the history is opened again on its files first.
func (e *henv) metaResume() *MetaResume {
	e.t.Helper()
	e.reopen()
	r, err := e.h.MetaResume(e.ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

// The position of the reader of the log of metadata is kept with the capture, and a restart reads it with
// the state that capture left.
func TestThePositionOfTheLogIsKeptWithTheCapture(t *testing.T) {
	e := newHEnv(t)
	first := baseTopo(hist0.UnixMilli())
	e.ingestWith(first, &Exact{MetaPos: &MetaPos{Offset: 1234, Epoch: 7, Valid: true}})
	r := e.metaResume()
	if r == nil || r.Pos != (MetaPos{Offset: 1234, Epoch: 7, Valid: true}) || r.At != first.At || r.State == nil || len(r.State.Brokers) != len(first.Brokers) {
		t.Fatalf("after the restart: %+v", r)
	}
	if e.count(first.At, `SELECT count(*) FROM meta WHERE key IN ('metalog_offset', 'metalog_epoch')`) != 2 {
		t.Errorf("the position is not in the meta table of the file")
	}
}

// No position, no resumption: a history that never had one, and the captures of a cluster with no log read.
func TestWithoutAPositionThereIsNothingToResumeFrom(t *testing.T) {
	e := newHEnv(t)
	if r := e.metaResume(); r != nil {
		t.Fatalf("an empty history resumes: %+v", r)
	}
	first := baseTopo(hist0.UnixMilli())
	e.ingest(first, CaptureOK)
	e.ingestWith(next(first, 30*time.Second), &Exact{})
	if r := e.metaResume(); r != nil {
		t.Fatalf("captures that tell no position resume: %+v", r)
	}
}

// A capture that says the reader has no position to resume from removes it, and one that says nothing (a
// capture that failed) leaves the one before.
func TestThePositionIsRemovedOrKeptByTheCaptureThatFollows(t *testing.T) {
	e := newHEnv(t)
	first := baseTopo(hist0.UnixMilli())
	e.ingestWith(first, &Exact{MetaPos: &MetaPos{Offset: 10, Epoch: 2, Valid: true}})

	if err := e.h.RecordFailure(e.ctx, first.At+10_000, errors.New("down")); err != nil {
		t.Fatal(err)
	}
	e.ingest(next(first, 20*time.Second), CaptureOK)
	r := e.metaResume()
	if r == nil || r.Pos.Offset != 10 || r.Pos.Epoch != 2 {
		t.Fatalf("a failure and a capture that tells nothing took the position away: %+v", r)
	}

	third := next(first, 40*time.Second)
	e.ingestWith(third, &Exact{MetaPos: &MetaPos{Offset: 55, Epoch: 2, Valid: true}})
	if r := e.metaResume(); r == nil || r.Pos.Offset != 55 {
		t.Fatalf("the position of the last capture: %+v", r)
	}
	e.ingestWith(next(first, 60*time.Second), &Exact{MetaPos: &MetaPos{}})
	if r := e.metaResume(); r != nil {
		t.Fatalf("the reader had no position, the restart resumes: %+v", r)
	}
	if e.count(first.At, `SELECT count(*) FROM meta WHERE key IN ('metalog_offset', 'metalog_epoch')`) != 0 {
		t.Errorf("the keys of the position are still in the file")
	}
}

// A position is kept by the transaction of its capture: one that does not commit leaves the one before.
func TestAPositionWrittenByACaptureThatDoesNotCommitIsNotKept(t *testing.T) {
	e := newHEnv(t)
	first := baseTopo(hist0.UnixMilli())
	e.ingestWith(first, &Exact{MetaPos: &MetaPos{Offset: 10, Epoch: 2, Valid: true}})
	failed := errors.New("injected: the commit does not happen")
	e.h.beforeCommit = func() error { return failed }
	if _, _, err := e.h.IngestWith(e.ctx, next(first, 30*time.Second), CaptureOK, time.Millisecond, &Exact{MetaPos: &MetaPos{Offset: 99, Epoch: 3, Valid: true}}); !errors.Is(err, failed) {
		t.Fatalf("the capture whose commit fails: %v", err)
	}
	e.h.beforeCommit = nil
	if r := e.metaResume(); r == nil || r.Pos.Offset != 10 {
		t.Fatalf("after the failed commit: %+v", r)
	}
	// and the same in memory, without a restart: the next capture does not carry the 99 over
	e.ingest(next(first, 60*time.Second), CaptureOK)
	if r, err := e.h.MetaResume(e.ctx); err != nil || r == nil || r.Pos.Offset != 10 {
		t.Fatalf("in memory after the failed commit: %+v %v", r, err)
	}
}

// The file of a new week carries the position too, also when the first line of the week is a failure:
// a restart in that week resumes.
func TestThePositionFollowsTheChangeOfWeek(t *testing.T) {
	e := newHEnv(t)
	sunday := time.Date(2026, 11, 1, 23, 59, 40, 0, time.UTC) // the last seconds of 2026-W44
	first := baseTopo(sunday.UnixMilli())
	e.ingestWith(first, &Exact{MetaPos: &MetaPos{Offset: 77, Epoch: 4, Valid: true}})
	monday := sunday.Add(40 * time.Second)
	if err := e.h.RecordFailure(e.ctx, monday.UnixMilli(), errors.New("down")); err != nil {
		t.Fatal(err)
	}
	if r := e.metaResume(); r == nil || r.Pos.Offset != 77 {
		t.Fatalf("the failure that opened the week: %+v", r)
	}
	e.ingestWith(next(first, 60*time.Second), &Exact{MetaPos: &MetaPos{Offset: 90, Epoch: 4, Valid: true}})
	if r := e.metaResume(); r == nil || r.Pos.Offset != 90 {
		t.Fatalf("a capture of the new week: %+v", r)
	}
}
