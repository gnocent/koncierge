package store

import (
	"context"
	"testing"
	"time"
)

// kafkaIDWithin asks the history for its id and fails the test if the answer does not come within a second: the call
// blocks when it waits for the ingestion.
func kafkaIDWithin(t *testing.T, e *henv, what string) string {
	t.Helper()
	type answer struct {
		id  string
		err error
	}
	got := make(chan answer, 1)
	go func() {
		id, err := e.h.KafkaID(context.Background())
		got <- answer{id, err}
	}()
	select {
	case a := <-got:
		if a.err != nil {
			t.Fatalf("%s: %v", what, a.err)
		}
		return a.id
	case <-time.After(time.Second):
		t.Fatalf("%s: KafkaID waits for the ingestion", what)
		return ""
	}
}

// Once the history keeps an id, KafkaID gives it from memory: it waits for no ingestion, purge or compaction under way (they
// hold the lock of the ingestion for as long as they take), and it reads no database. The guard of the collector asks for it
// after every reading it means to keep.
func TestTheKeptClusterIDIsGivenWhileAnIngestionHoldsTheLock(t *testing.T) {
	e := newHEnv(t)
	at := hist0.UnixMilli()

	// Before any id: the answer is the old one, empty, and it is not kept.
	if id, err := e.h.KafkaID(e.ctx); err != nil || id != "" {
		t.Fatalf("empty base: %q, %v", id, err)
	}

	// The first ingestion sets it; from then on a long write does not hold the answer back, nor does a mirror that was
	// dropped, nor a database that is closed.
	e.ingest(baseTopo(at), CaptureOK)
	e.h.imu.Lock()
	e.h.cs = nil // after a failed write the mirror is read again from the file at the next use
	if id := kafkaIDWithin(t, e, "after the first ingestion"); id != "kafka-id-1" {
		t.Errorf("after the first ingestion: %q", id)
	}
	e.h.imu.Unlock()
	if err := e.h.Close(); err != nil {
		t.Fatal(err)
	}
	if id := kafkaIDWithin(t, e, "on a closed history"); id != "kafka-id-1" {
		t.Errorf("on a closed history (nothing is read): %q", id)
	}

	// A history opened on a base that keeps one has it at once.
	e.open()
	e.h.imu.Lock()
	e.h.cs = nil
	if id := kafkaIDWithin(t, e, "after the opening"); id != "kafka-id-1" {
		t.Errorf("after the opening: %q", id)
	}
	e.h.imu.Unlock()
}
