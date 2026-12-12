package store

import (
	"strings"
	"testing"
)

// The screen of the requests (web/src/pages/Approvals.svelte) tells a request cut by a stop of
// Koncierge from one whose action failed by this prefix of its result, there being no state for
// it: a text reworded here would show them as failures again.
func TestTheInterruptedResultKeepsItsPrefix(t *testing.T) {
	if !strings.HasPrefix(InterruptedResult, "interrupted:") {
		t.Errorf("%q: the screen of the requests reads it by its prefix", InterruptedResult)
	}
}
