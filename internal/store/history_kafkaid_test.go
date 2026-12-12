package store

import (
	"errors"
	"testing"
	"time"
)

// The id that Kafka gives at the first contact is kept: an empty answer does not replace it, another id is
// refused before anything is written, and it survives a restart.
func TestTheKeptClusterIDIsNeverReplaced(t *testing.T) {
	e := newHEnv(t)
	at := hist0.UnixMilli()

	// An empty base keeps nothing, and a first capture without an id keeps nothing either.
	if id, err := e.h.KafkaID(e.ctx); err != nil || id != "" {
		t.Fatalf("empty base: %q, %v", id, err)
	}
	blank := baseTopo(at)
	blank.ClusterID = ""
	e.ingest(blank, CaptureOK)
	if id, _ := e.h.KafkaID(e.ctx); id != "" {
		t.Fatalf("a capture without an id kept %q", id)
	}

	// The first id given is kept.
	first := next(baseTopo(at), time.Minute)
	e.ingest(first, CaptureOK)
	if id, _ := e.h.KafkaID(e.ctx); id != "kafka-id-1" {
		t.Fatalf("first id: %q", id)
	}

	// An empty id afterwards is ignored: the capture is stored, the id stays.
	empty := next(first, time.Minute)
	empty.ClusterID = ""
	e.ingest(empty, CaptureOK)
	if id, _ := e.h.KafkaID(e.ctx); id != "kafka-id-1" {
		t.Fatalf("an empty id replaced it: %q", id)
	}

	// Another id: refused, with nothing written.
	captures := e.count(at, `SELECT count(*) FROM capture`)
	other := next(empty, time.Minute)
	other.ClusterID = "kafka-id-2"
	_, _, err := e.h.Ingest(e.ctx, other, CaptureOK, time.Millisecond)
	var changed *ClusterChangedError
	if !errors.As(err, &changed) || changed.Expected != "kafka-id-1" || changed.Received != "kafka-id-2" {
		t.Fatalf("another id: %v", err)
	}
	if n := e.count(at, `SELECT count(*) FROM capture`); n != captures {
		t.Errorf("captures: %d, then %d", captures, n)
	}
	if id, _ := e.h.KafkaID(e.ctx); id != "kafka-id-1" {
		t.Fatalf("another id replaced it: %q", id)
	}

	// After a restart the id is still the first one, and the first cluster is taken again.
	e.reopen()
	if id, _ := e.h.KafkaID(e.ctx); id != "kafka-id-1" {
		t.Fatalf("after the restart: %q", id)
	}
	back := next(other, time.Minute)
	back.ClusterID = "kafka-id-1"
	e.ingest(back, CaptureOK)
}

// An id written by an ingestion whose commit fails is not kept: it is not held in memory, not on the disk, and the
// next ingestion, with another id, is a first contact. The failure comes after every write of the transaction, by
// the seam of the tests (beforeCommit).
func TestAnIDWrittenByAnIngestionThatDoesNotCommitIsNotKept(t *testing.T) {
	e := newHEnv(t)
	at := hist0.UnixMilli()
	failed := errors.New("injected: the commit does not happen")
	e.h.beforeCommit = func() error { return failed }
	first := baseTopo(at) // the id "kafka-id-1", the one of the cluster A
	if _, _, err := e.h.Ingest(e.ctx, first, CaptureOK, time.Millisecond); !errors.Is(err, failed) {
		t.Fatalf("the ingestion whose commit fails: %v", err)
	}
	if id, err := e.h.KafkaID(e.ctx); err != nil || id != "" {
		t.Fatalf("in memory after the failure: %q, %v", id, err)
	}
	e.reopen()
	if id, err := e.h.KafkaID(e.ctx); err != nil || id != "" {
		t.Fatalf("on the disk, after the restart: %q, %v", id, err)
	}

	// Nothing is kept: another id is a first contact, not a change of cluster.
	other := clone(first)
	other.ClusterID = "kafka-id-2"
	e.ingest(other, CaptureOK)
	if id, _ := e.h.KafkaID(e.ctx); id != "kafka-id-2" {
		t.Fatalf("the id of the first contact that lands: %q", id)
	}
	e.reopen()
	if id, _ := e.h.KafkaID(e.ctx); id != "kafka-id-2" {
		t.Fatalf("after another restart: %q", id)
	}
}

// The request of DeclareGap is served by a transaction that lands: one that fails at the commit, after the gap was
// written in it, leaves the request for the next line stored.
func TestDeclareGapSurvivesACommitThatFails(t *testing.T) {
	e := newHEnv(t)
	e.h.SetGapOver(time.Hour)
	first := baseTopo(hist0.UnixMilli())
	e.ingest(first, CaptureOK)
	e.h.DeclareGap()

	failed := errors.New("injected: the commit does not happen")
	e.h.beforeCommit = func() error { return failed }
	if _, _, err := e.h.Ingest(e.ctx, next(first, 20*time.Second), CaptureOK, time.Millisecond); !errors.Is(err, failed) {
		t.Fatalf("the ingestion whose commit fails: %v", err)
	}
	if g := e.gapEvents(); len(g) != 0 {
		t.Fatalf("a gap told by a transaction that did not commit: %+v", g)
	}
	e.h.beforeCommit = nil

	later := next(first, 30*time.Second)
	e.ingest(later, CaptureOK)
	e.ingest(next(first, 60*time.Second), CaptureOK)
	g := e.gapEvents()
	if len(g) != 1 || g[0].TsLo != first.At || g[0].TsHi != later.At {
		t.Fatalf("gaps %+v, want one from %d to %d", g, first.At, later.At)
	}
}
