package clusters

import (
	"testing"

	"koncierge/internal/store"
)

// A change of client names is worded with its two whole counts.
func TestAChangeOfClientsIsWordedForTheExport(t *testing.T) {
	e := store.Event{Type: store.EvGroupClientsChanged, Subject: "billing", Details: []byte(`{"new":["a"],"gone":["b","c"],"new_total":1,"gone_total":2}`)}
	if got, want := historyMessage(e), "group clients changed billing: 1 new, 2 gone"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}
