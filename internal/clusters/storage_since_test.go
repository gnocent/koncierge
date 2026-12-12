package clusters

import (
	"os"
	"testing"

	"koncierge/internal/diag"
)

// storageIssue is the problem storage_failed as the collection says it now, nil without one.
func (r *rig) storageIssue() *diag.Issue {
	for _, is := range r.c.collectionIssue() {
		if is.Kind == diag.KindStorageFailed {
			return &is
		}
	}
	return nil
}

// storage_failed says since when the history no longer takes writes: the instant of the first failure, the same
// while the failure lasts, and nothing once the writes go through again.
func TestStorageFailedSaysSince(t *testing.T) {
	r := newRig(t)
	r.run(2)
	if is := r.storageIssue(); is != nil {
		t.Fatalf("storage_failed before any failure: %+v", is)
	}
	// As a full disk would: the files can no longer be written.
	if err := r.c.hist.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(r.c.hist.Dir(), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(r.c.hist.Dir(), 0o750) })
	failedAt := r.clk.Now().UnixMilli()
	r.run(1)
	for range 3 {
		r.run(2)
		if is := r.storageIssue(); is == nil || is.Since != failedAt {
			t.Fatalf("during the failure: %+v, want since %d", is, failedAt)
		}
	}
	if err := os.Chmod(r.c.hist.Dir(), 0o750); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	if is := r.storageIssue(); is != nil {
		t.Errorf("the writes go through again: %+v", is)
	}
}
