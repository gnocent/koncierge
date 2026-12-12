package clusters

import (
	"testing"

	"koncierge/internal/streams"
)

// The restorations and the estimates that the store did not give are null, never an empty list: "not read" and "none"
// are told apart by the JSON.
func TestStreamsRestoresNotReadAreNullAndNoneIsEmpty(t *testing.T) {
	views, est := (&Cluster{}).streamsRestoreViewsOf(nil, "app", streams.State{})
	if views != nil || est != nil {
		t.Errorf("store absent: %v %v", views, est)
	}
	views, est = streamsRestoreViewsFrom(nil, streams.State{})
	if views == nil || len(views) != 0 || len(est) == 0 {
		t.Errorf("read, none seen: %v %v", views, est)
	}
}
