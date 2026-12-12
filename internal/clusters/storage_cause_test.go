package clusters

import (
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
)

// storage_failed says that the disk is full by a field of its own, not by the text of the error: the interface says
// it in its words. Any other error carries the text alone.
func TestStorageFailedSaysTheDiskIsFull(t *testing.T) {
	full := storageFailed(collector.Health{StoreError: "put series: database or disk is full (13)", StoreErrorSince: 42, StoreDiskFull: true})
	if full.Cause != diag.CauseDiskFull || full.Since != 42 || full.Subject == "" {
		t.Errorf("a full disk: %+v", full)
	}
	b, err := json.Marshal(full)
	if err != nil || !strings.Contains(string(b), `"cause":"disk_full"`) {
		t.Errorf("served: %s, %v", b, err)
	}
	other := storageFailed(collector.Health{StoreError: "unable to open database file (14)", StoreErrorSince: 42})
	if b, _ := json.Marshal(other); other.Cause != "" || strings.Contains(string(b), "cause") {
		t.Errorf("another error: %s", b)
	}
}
