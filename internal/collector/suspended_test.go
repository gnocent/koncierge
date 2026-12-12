package collector

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"koncierge/internal/store"
)

// A suspended history is no failure of the storage: the captures, the flush of the series and the retention
// that meet it say nothing of an error, the health does not raise a problem, and what the memory holds is
// kept for the history that writes again.
func TestSuspendedHistoryIsNoStorageFailure(t *testing.T) {
	r := newRig(t)
	logs := r.withLog()
	r.run(4)
	if h := r.coll.Health(); h.StoreError != "" {
		t.Fatalf("before: %+v", h)
	}
	r.hist.Suspend()
	logs.Reset()
	r.run(4)
	r.coll.flush(r.ctx)
	r.coll.prune(r.ctx, r.clk.Now().Add(400*24*time.Hour))
	if h := r.coll.Health(); h.StoreError != "" || h.StoreDiskFull || h.StoreErrorSince != 0 {
		t.Errorf("a suspended history is reported as a failure: %+v", h)
	}
	if out := logs.String(); strings.Contains(out, "level=ERROR") {
		t.Errorf("a suspended history is logged as an error:\n%s", out)
	}
	if !r.coll.Health().LastTopologyOK {
		t.Error("the direct reading stopped with the history")
	}

	// A failure that came before stays told while suspended, and goes with the first write that succeeds.
	r.coll.storeHealth(&r.coll.ingestFailure, errors.New("disk"))
	r.coll.storeHealth(&r.coll.ingestFailure, fmt.Errorf("ingest: %w", store.ErrSuspended))
	if h := r.coll.Health(); h.StoreError == "" {
		t.Error("a suspended write cleared a failure it knows nothing of")
	}
	r.hist.Resume()
	r.run(2)
	if h := r.coll.Health(); h.StoreError != "" {
		t.Errorf("after the resume: %+v", h)
	}
}
