package clusters

import (
	"testing"

	"koncierge/internal/store"
)

// The journal of the metadata becomes restarts: the return at the date of the event, the departure down_ms before.
func TestSeenJournalOf(t *testing.T) {
	got := seenJournalOf([]store.Event{
		{Type: store.EvBrokerRestarted, Subject: "3", TsHi: 100_000, Details: []byte(`{"down_ms":40000}`)},
		{Type: store.EvBrokerRestarted, Subject: "x", TsHi: 100_000},
		{Type: "leader_changed", Subject: "t-0", TsHi: 100_000},
		{Type: store.EvBrokerRestarted, Subject: "4", TsHi: 90_000, Details: []byte(`{"at":80000}`)},
	})
	if len(got) != 2 || got[0].Broker != 3 || got[0].Down != 60_000 || got[0].Back != 100_000 || got[1].Broker != 4 || got[1].Down != 80_000 || got[1].Back != 80_000 {
		t.Fatalf("%+v", got)
	}
}
