package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

func TestFleetSummaryGivesTheVersionsTheBrokersRun(t *testing.T) {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}}}
	rels := []store.BrokerRelease{
		{Broker: 1, Line: "3.9", Patch: "3.9.1"},
		{Broker: 2, Line: "4.0", Patch: "4.0.0"},
		{Broker: 3, Line: "3.9"},                 // its fix is not known: 3.9.1 says more
		{Broker: 9, Line: "2.8", Patch: "2.8.2"}, // gone from the cluster
	}
	if got := runBy(topo, rels); !slices.Equal(got, []string{"4.0.0", "3.9.1"}) {
		t.Fatalf("versions %v, want 4.0.0 then 3.9.1", got)
	}
	if got := runBy(topo, nil); got != nil {
		t.Fatalf("versions %v without a reading, want none", got)
	}
}
