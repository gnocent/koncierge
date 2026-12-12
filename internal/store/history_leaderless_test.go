package store

import (
	"slices"
	"testing"
	"time"

	"koncierge/internal/source"
)

// A group whose partition of __consumer_offsets has lost its leader is not listed, and nothing is wrong with the other
// coordinators: it must not be noted as deleted. The others are still judged.
func TestGroupWithoutOffsetsLeaderIsNotClosed(t *testing.T) {
	e := newHEnv(t)
	cur := baseTopo(hist0.UnixMilli())
	// Two partitions, one for each group.
	n := 2
	for source.OffsetsPartition("billing", n) == source.OffsetsPartition("analytics", n) {
		n++
	}
	idx := slices.IndexFunc(cur.Topics, func(tp source.Topic) bool { return tp.Name == source.OffsetsTopic })
	cur.Topics[idx].Partitions = nil
	for p := range n {
		cur.Topics[idx].Partitions = append(cur.Topics[idx].Partitions, source.Partition{ID: int32(p), Leader: 2, LeaderEpoch: 1, Replicas: []int32{2, 4, 6}, ISR: []int32{2, 4, 6}})
	}
	e.ingest(cur, CaptureOK)
	pb := source.OffsetsPartition("billing", n)

	// The partition of billing has no leader: billing is not listed, analytics is, and the reading is complete.
	cur = next(cur, 30*time.Second)
	cur.Topics[idx].Partitions[pb].Leader = -1
	cur.Groups = slices.DeleteFunc(cur.Groups, func(g source.Group) bool { return g.Name == "billing" })
	_, evs := e.ingest(cur, CaptureOK)
	noDeleted(t, evs)
	// It stays so for as long as the incident lasts.
	cur = next(cur, 30*time.Second)
	_, evs = e.ingest(cur, CaptureOK)
	noDeleted(t, evs)
	if got, _, err := e.h.StateAt(e.ctx, cur.At); err != nil || got.Group("billing") == nil {
		t.Fatalf("billing closed during the incident: %v", err)
	}

	// The others are closed during the incident: analytics (another partition) is gone for real.
	cur = next(cur, 30*time.Second)
	cur.Groups = nil
	_, evs = e.ingest(cur, CaptureOK)
	wantEvents(t, evs, EvGroupDeleted)
	if ev := eventOf(t, evs, EvGroupDeleted); ev.Subject != "analytics" {
		t.Fatalf("%+v", ev)
	}

	// The leader is back: the first complete reading without billing keeps it, the second closes it.
	cur = next(cur, 30*time.Second)
	cur.Topics[idx].Partitions[pb].Leader = 4
	_, evs = e.ingest(cur, CaptureOK)
	noDeleted(t, evs)
	cur = next(cur, 30*time.Second)
	_, evs = e.ingest(cur, CaptureOK)
	wantEvents(t, evs, EvGroupDeleted)
	if ev := eventOf(t, evs, EvGroupDeleted); ev.Subject != "billing" {
		t.Fatalf("%+v", ev)
	}
}

// A group that comes back as soon as its leader does is never closed.
func TestGroupWithoutOffsetsLeaderComesBack(t *testing.T) {
	e := newHEnv(t)
	cur := baseTopo(hist0.UnixMilli())
	e.ingest(cur, CaptureOK)
	lost := next(cur, 30*time.Second)
	lost.Topics[slices.IndexFunc(lost.Topics, func(tp source.Topic) bool { return tp.Name == source.OffsetsTopic })].Partitions[0].Leader = -1
	lost.Groups = nil
	_, evs := e.ingest(lost, CaptureOK)
	noDeleted(t, evs)
	back := next(cur, 60*time.Second)
	back.Groups = back.Groups[:1] // the listing lags the election: one group is already there
	_, evs = e.ingest(back, CaptureOK)
	noDeleted(t, evs)
	back = next(cur, 90*time.Second)
	_, evs = e.ingest(back, CaptureOK)
	noDeleted(t, evs)
}

// noDeleted fails when a group was closed (the leader that is lost or back makes other events: partition offline, online).
func noDeleted(t *testing.T, evs []Event) {
	t.Helper()
	for _, ev := range evs {
		if ev.Type == EvGroupDeleted {
			t.Fatalf("group closed: %+v", ev)
		}
	}
}

// LastGroups gives the coordinator of each group of the last capture, nil before any capture.
func TestLastGroups(t *testing.T) {
	e := newHEnv(t)
	if got, err := e.h.LastGroups(e.ctx); err != nil || got != nil {
		t.Fatalf("%v %v", got, err)
	}
	cur := baseTopo(hist0.UnixMilli())
	e.ingest(cur, CaptureOK)
	got, err := e.h.LastGroups(e.ctx)
	if err != nil || len(got) != len(cur.Groups) {
		t.Fatalf("%v %v", got, err)
	}
	for _, g := range cur.Groups {
		if got[g.Name] != g.Coordinator {
			t.Errorf("%s: %d, want %d", g.Name, got[g.Name], g.Coordinator)
		}
	}
}

// A group that left the last capture is not in LastGroups (only the open rows of group_iv are read).
func TestLastGroupsLeavesOutTheGroupsClosed(t *testing.T) {
	e := newHEnv(t)
	cur := baseTopo(hist0.UnixMilli())
	e.ingest(cur, CaptureOK)
	next := baseTopo(hist0.UnixMilli() + 60_000)
	gone := next.Groups[0].Name
	next.Groups = next.Groups[1:]
	e.ingest(next, CaptureOK)
	got, err := e.h.LastGroups(e.ctx)
	if _, ok := got[gone]; err != nil || ok || len(got) != len(next.Groups) {
		t.Fatalf("%v %v", got, err)
	}
}
