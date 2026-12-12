package collector

import (
	"testing"
	"time"

	"koncierge/internal/store"
)

// A new client is told once, by the capture that read it, and its row is on the disk with the event, before the due date of the
// marks.
func TestClientChangeIsToldOnceWithItsCapture(t *testing.T) {
	r := newRig(t)
	r.capture()
	var group, name string
	r.coll.clientMu.Lock()
	for g, cg := range r.coll.clients.groups {
		for n := range cg.rows {
			group, name = g, n
		}
	}
	if group == "" {
		r.coll.clientMu.Unlock()
		t.Fatal("the simulator has no client")
	}
	cg := r.coll.clients.groups[group]
	cg.since.FirstMs -= (25 * time.Hour).Milliseconds() // the group is primed
	cg.since.JudgedMs -= (25 * time.Hour).Milliseconds()
	delete(cg.rows, name) // never seen: it is new at the next reading
	r.coll.clientMu.Unlock()
	r.capture()
	evs := about(r.journal(store.EvGroupClientsChanged), group)
	if len(evs) != 1 {
		t.Fatalf("%d events for %s, want 1", len(evs), group)
	}
	rows, err := r.hist.LoadClientSeen(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, row := range rows {
		if row.Kind == store.ClientKindClient && row.Grp == group && row.Name == name && row.NewMs != 0 {
			found = true
		}
	}
	if !found {
		t.Error("the row of the new client is not on the disk with its event")
	}
	r.capture()
	if n := len(about(r.journal(store.EvGroupClientsChanged), group)); n != 1 {
		t.Errorf("told again: %d events", n)
	}
}

// What a capture did not take stays for the next one; what it took is gone for good.
func TestClientChangesStayUntilTaken(t *testing.T) {
	r := newRig(t)
	r.coll.clientMu.Lock()
	r.coll.clientEvents = []store.ClientChange{{Group: "g", New: []string{"a-1"}, NewTotal: 1}}
	r.coll.clientMu.Unlock()
	first, _ := r.coll.clientChangesFor()
	again, done := r.coll.clientChangesFor()
	if len(first) != 1 || len(again) != 1 {
		t.Fatalf("a failed capture loses the change: %d, %d", len(first), len(again))
	}
	done()
	if left, _ := r.coll.clientChangesFor(); len(left) != 0 {
		t.Errorf("taken twice: %+v", left)
	}
}
