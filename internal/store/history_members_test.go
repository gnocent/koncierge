package store

import (
	"testing"
	"time"

	"koncierge/internal/source"
)

// A change of members with nobody coming and nobody leaving (the same members, their partitions
// moved: what a group of KIP-848 does at each reconciliation, 16 of 29 changes at the bench) says
// nothing to the person who reads the journal: it is not written there. The history of the group
// keeps the new assignment all the same.
func TestAChangeOfMembersWithoutArrivalOrDepartureIsNotJournaled(t *testing.T) {
	e, first := exactEnv(t)
	second := next(first, 30*time.Second)
	g := second.Group("billing")
	g.Members = []source.Member{
		{ID: "m1", ClientID: "c", ClientHost: "/10.0.0.1", Assigned: map[string][]int32{"orders": {0}}},
		{ID: "m2", ClientID: "c", ClientHost: "/10.0.0.2", Assigned: map[string][]int32{"orders": {1, 2}}},
	}
	_, evs := e.ingestWith(second, nil)
	wantEvents(t, evs)
	got, _, err := e.h.StateAt(e.ctx, second.At)
	if err != nil {
		t.Fatal(err)
	}
	if m := got.Group("billing").Members; len(m) != 2 || len(m[0].Assigned["orders"]) != 1 {
		t.Fatalf("the history lost the new assignment: %+v", m)
	}

	// Somebody comes: written, with who.
	third := next(second, 30*time.Second)
	third.Group("billing").Members = append(third.Group("billing").Members, source.Member{ID: "m3", ClientID: "c", ClientHost: "/10.0.0.3"})
	_, evs = e.ingestWith(third, nil)
	wantEvents(t, evs, EvGroupMembersChanged)
	if ev := eventOf(t, evs, EvGroupMembersChanged); string(ev.Details) != `{"from":2,"joined":["m3"],"left":[],"to":3}` {
		t.Fatalf("%s", ev.Details)
	}
}

// The epoch of a member and its target move at each reconciliation of a group of the consumer protocol:
// they open no interval of members, and the history does not give them back.
func TestTheEpochAndTheTargetOfAMemberOpenNoInterval(t *testing.T) {
	e, first := exactEnv(t)
	ep1, ep2 := int32(3), int32(4)
	t1, t2 := map[string][]int32{"orders": {0}}, map[string][]int32{}
	members := func(ep *int32, target *map[string][]int32) []source.Member {
		return []source.Member{{ID: "m1", ClientID: "c", ClientHost: "/10.0.0.1", Assigned: map[string][]int32{"orders": {0}}, MemberEpoch: ep, Target: target}}
	}
	first.Group("billing").Members = members(&ep1, &t1)
	e.ingestWith(first, nil)
	second := next(first, 30*time.Second)
	second.Group("billing").Members = members(&ep2, &t2)
	e.ingestWith(second, nil)
	got, _, err := e.h.StateAt(e.ctx, second.At)
	if err != nil {
		t.Fatal(err)
	}
	m := got.Group("billing").Members
	if len(m) != 1 || m[0].MemberEpoch != nil || m[0].Target != nil {
		t.Fatalf("the history gives back the epoch or the target: %+v", m)
	}
	if a, b := jsonMembers(members(&ep1, &t1)), jsonMembers(members(&ep2, &t2)); a != b {
		t.Fatalf("the epoch or the target changes the key of the interval:\n%s\n%s", a, b)
	}
	in := members(&ep1, &t1)
	jsonMembers(in)
	if in[0].MemberEpoch == nil || in[0].Target == nil {
		t.Fatal("jsonMembers changed the members it was given")
	}
}
