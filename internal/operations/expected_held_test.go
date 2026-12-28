package operations

import "testing"

// The alerts were read and none is held: an empty list, not the absence of a reading.
func TestHeldAlertsNone(t *testing.T) {
	if out := heldAlerts(nil, nil, 0); out == nil {
		t.Fatal("nil")
	}
}
