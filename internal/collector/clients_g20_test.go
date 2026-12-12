package collector

import (
	"context"
	"testing"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// G20: when the rows of the last run could not be read, nothing is written over them.
func TestClientsNothingWrittenWhenTheLoadFailed(t *testing.T) {
	r := newRig(t)
	cancelled, cancel := context.WithCancel(r.ctx)
	cancel()
	r.coll.readClients(cancelled)
	r.coll.observeClients(&source.Topology{At: 1_800_000_000_000, Groups: []source.Group{{Name: "g", Members: []source.Member{{ClientID: "app-1", ClientHost: "/10.0.0.1"}}}}})
	calls := 0
	r.coll.putClients = func(context.Context, []store.ClientSeen, []store.ClientSeenKey) error { calls++; return nil }
	if err := r.coll.flushClients(r.ctx); err != nil {
		t.Fatal(err)
	}
	r.coll.clientMu.Lock()
	for _, g := range r.coll.clients.groups {
		for _, row := range g.rows {
			row.urgent = true
		}
	}
	r.coll.clientMu.Unlock()
	r.coll.flushUrgentClients(r.ctx)
	if calls != 0 {
		t.Errorf("%d writes after a failed load", calls)
	}
}

// G18: the write that goes with a capture says it is urgent and carries no instant of write; the due write carries one.
func TestClientsUrgentWriteCarriesNoInstant(t *testing.T) {
	r := newRig(t)
	r.coll.observeClients(&source.Topology{At: 1_800_000_000_000, Groups: []source.Group{{Name: "g", Members: []source.Member{{ClientID: "app-1", ClientHost: "/10.0.0.1"}}}}})
	r.coll.clientMu.Lock()
	for _, g := range r.coll.clients.groups {
		for _, row := range g.rows {
			row.urgent = true
		}
	}
	r.coll.clientMu.Unlock()
	var kinds []string
	r.coll.putClients = func(_ context.Context, rows []store.ClientSeen, _ []store.ClientSeenKey) error {
		for _, row := range rows {
			if row.Kind == store.ClientKindSaved || row.Kind == store.ClientKindUrgent {
				kinds = append(kinds, row.Kind)
			}
		}
		return nil
	}
	r.coll.flushUrgentClients(r.ctx)
	if err := r.coll.flushClients(r.ctx); err != nil {
		t.Fatal(err)
	}
	if len(kinds) != 2 || kinds[0] != store.ClientKindUrgent || kinds[1] != store.ClientKindSaved {
		t.Errorf("markers %v, want [urgent saved]", kinds)
	}
}
