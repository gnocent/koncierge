package history

import (
	"testing"

	"koncierge/internal/chronicle"
	"koncierge/internal/store"
)

// The chronicle names a connector "<connect>/<connector>", and reads its events by that subject: it is the one the journal writes.
func TestTheSubjectOfAConnectorEventIsTheNameTheChronicleReadsBy(t *testing.T) {
	evs := events("main", &auditRead{}, []Change{{Type: store.EvConnectorFailed, Severity: store.SevWarn, Connector: "orders-sink", Details: map[string]any{}}})
	if len(evs) != 1 || evs[0].Subject != "main/orders-sink" {
		t.Fatalf("events: %+v", evs)
	}
	if o := (chronicle.Object{Kind: chronicle.KindConnector, Name: "main/orders-sink"}); o.Name != evs[0].Subject {
		t.Errorf("the object %v is not read by %q", o, evs[0].Subject)
	}
}
