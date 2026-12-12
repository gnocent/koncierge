package collector

import (
	"testing"

	"koncierge/internal/store"
)

// G3: the time of a stop already moved on by the load is not counted again by the first empty reading.
func TestClientsEmptyGroupDoesNotCountTwiceTheStop(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0 + 10*hMs)
	tr.Load([]store.ClientSeen{
		{Kind: store.ClientKindSince, Grp: "g", FirstMs: t0, LastMs: t0, JudgedMs: t0 + 10*hMs},
		{Kind: store.ClientKindClient, Grp: "g", Name: "a", FirstMs: t0, LastMs: t0, JudgedMs: t0 + 10*hMs, Days: 1},
	})
	tr.Resume(t0 + 10*hMs)
	tr.Observe(t0+11*hMs, read("g"))
	if got := tr.groups["g"].since.JudgedMs; got != t0+11*hMs {
		t.Errorf("since judged %d ms after t0, want 11 h", got-t0)
	}
}

// G4: the time a group is empty is not the absence of its clients.
func TestClientsEmptyGroupIsNotTheAbsenceOfItsClients(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0 - 30*dMs)
	tr.Observe(t0, read("g", "a-1", "b-1"))
	tr.Observe(t0+2*hMs, read("g"))
	tr.Observe(t0+4*hMs, read("g"))
	row := tr.groups["g"].rows["a-1"]
	if row.JudgedMs != t0+4*hMs {
		t.Errorf("judged %d h after t0, want 4", (row.JudgedMs-t0)/hMs)
	}
	if !row.structural {
		t.Error("the moved judged date is not to write")
	}
}
