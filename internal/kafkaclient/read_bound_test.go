package kafkaclient

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kmsg"
)

// A scan to a stable offset that the caller listed reads up to it and no further, lists nothing
// itself, and ends on that offset without waiting for a silence.
func TestAScanCommittedToStopsAtTheEndGiven(t *testing.T) {
	fc, cl := fake(t)
	l := newTxLog(t, fc)
	l.write("plain", 3)
	l.transaction("committed", 2, &tryCommit) // 3, 4, marker 5: the stable offset is 6
	var listings atomic.Int32
	fc.ControlKey(int16(kmsg.ListOffsets), func(kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		listings.Add(1)
		return nil, nil, false
	})
	ctx := context.Background()

	var got scanned
	start := time.Now()
	if err := cl.ScanCommittedTo(ctx, "a", 0, 0, 4, got.add); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took >= scanIdle {
		t.Errorf("the scan waited for a silence (%s)", took)
	}
	if len(got.offsets) != 4 || got.offsets[3] != 3 || len(got.markers) != 0 {
		t.Errorf("offsets %v, markers %v", got.offsets, got.markers)
	}

	// The whole stable log, as the scan that lists its own end reads it.
	var all scanned
	if err := cl.ScanCommittedTo(ctx, "a", 0, 0, 6, all.add); err != nil || len(all.messages) != 5 || len(all.markers) != 1 {
		t.Errorf("%v: messages %v, markers %v", err, all.messages, all.markers)
	}

	// Nothing to read at or past the end given.
	var none scanned
	if err := cl.ScanCommittedTo(ctx, "a", 0, 4, 4, none.add); err != nil || len(none.offsets) != 0 {
		t.Errorf("%v: %v", err, none.offsets)
	}
	if n := listings.Load(); n != 0 {
		t.Errorf("the scan listed offsets %d times", n)
	}
}

// An end that is past what the broker has (its stable offset went back since the caller listed
// it) is no end: the scan reads what comes, then says the silence, and never returns nil.
func TestAScanCommittedToAnEndThatWentBackIsASilence(t *testing.T) {
	fc, cl := fake(t)
	l := newTxLog(t, fc)
	l.write("plain", 3)
	var got scanned
	err := cl.ScanCommittedTo(context.Background(), "a", 0, 0, 8, got.add)
	if !errors.Is(err, ErrScanIdle) || len(got.messages) != 3 {
		t.Errorf("%d read: %v", len(got.messages), err)
	}
}
