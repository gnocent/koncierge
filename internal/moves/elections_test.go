package moves

import (
	"log/slog"
	"slices"
	"testing"
	"time"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// electing reorders the first n partitions of a topic in the cluster (the leader stays where it was) and gives the items that
// ask for an election alone on that new order: nothing to reassign, the first replica is to lead.
func (k *rig) electing(topic string, n int) []store.MoveItem {
	k.t.Helper()
	var out []store.MoveItem
	for _, p := range k.read().Topic(topic).Partitions[:n] {
		order := []int32{p.Replicas[1], p.Replicas[0]}
		order = append(order, p.Replicas[2:]...)
		if err := k.c.Reassign(topic, p.ID, order); err != nil {
			k.t.Fatal(err)
		}
		out = append(out, store.MoveItem{Topic: topic, Partition: p.ID, Before: order, After: slices.Clone(order)})
	}
	k.read()
	for _, it := range out {
		if x := k.topo.Topic(topic).Partitions[it.Partition]; x.Leader == it.After[0] || !slices.Equal(x.Replicas, it.After) {
			k.t.Fatalf("the cluster is not ready for the election of %d: %+v", it.Partition, x)
		}
	}
	return out
}

func (k *rig) leaderOf(it store.MoveItem) int32 {
	k.t.Helper()
	return k.read().Topic(it.Topic).Partitions[it.Partition].Leader
}

// An election alone is never a reassignment: in a lot with real moves, only the moves are sent, and the first replica of the
// others is given the lead; the views and the counts know the moves only.
func TestElectionsAloneAreNeverSentAsReassignments(t *testing.T) {
	k := newRig(t, busy)
	elections := k.electing("t", 2)
	all := k.items("t")
	items := slices.Concat(elections, all[2:])
	rec := &recording{Source: k.c}
	k.r.src = rec
	id := k.start(items)
	j := k.run(id)
	if j.State != store.MoveDone {
		t.Fatalf("%+v", j)
	}
	for _, m := range rec.sent {
		if slices.ContainsFunc(elections, func(it store.MoveItem) bool { return refOf(it) == m.PartitionRef }) {
			t.Errorf("an election alone was sent as a reassignment: %+v", m)
		}
	}
	if len(rec.sent) != len(all)-2 {
		t.Errorf("%d reassignments sent, %d moves planned", len(rec.sent), len(all)-2)
	}
	for _, it := range elections {
		if l := k.leaderOf(it); l != it.After[0] {
			t.Errorf("partition %d: led by %d, first replica %d", it.Partition, l, it.After[0])
		}
	}
	if j.Counts[store.ItemDone] != len(all)-2 {
		t.Errorf("the counts include the elections: %+v", j.Counts)
	}
	if shown, err := k.st.MoveItemsFailing(k.ctx, id, "", "", 1000, 0); err != nil || len(shown) != len(all)-2 {
		t.Errorf("%d items shown: %v", len(shown), err)
	}
	if every, err := k.st.MoveItems(k.ctx, id, store.ItemDone, 1000, 0); err != nil || len(every) != len(items) {
		t.Errorf("the runner lost items: %d of %d: %v", len(every), len(items), err)
	}
	if _, back, err := k.r.Moved(k.ctx, id); err != nil || len(back) != len(all)-2 {
		t.Errorf("an undo would take back %d items, not %d: %v", len(back), len(all)-2, err)
	}
}

// An election alone is given on the replicas of the plan: another order meanwhile fails it and nobody is elected.
func TestAnElectionOnAnOtherOrderFails(t *testing.T) {
	k := newRig(t, busy)
	elections := k.electing("t", 2)
	rec := &recording{Source: k.c}
	k.r.src = rec
	id := k.start(elections)
	if err := k.r.Pause(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	p := k.read().Topic("t").Partitions[elections[0].Partition]
	if err := k.c.Reassign("t", p.ID, []int32{p.Replicas[2], p.Replicas[0], p.Replicas[1]}); err != nil {
		t.Fatal(err)
	}
	k.clk.Advance(time.Hour)
	k.read()
	if err := k.r.Resume(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	k.run(id)
	items, err := k.st.MoveItems(k.ctx, id, store.ItemFailed, 10, 0)
	if err != nil || len(items) != 1 || items[0].Error != "replicas_differ" {
		t.Fatalf("%+v %v", items, err)
	}
	if got := k.leaderOf(elections[0]); got == k.topo.Topic("t").Partitions[p.ID].Replicas[0] {
		t.Errorf("a partition on another order was elected: %d", got)
	}
	if len(rec.sent) != 0 {
		t.Errorf("%d reassignments for elections", len(rec.sent))
	}
}

// A job of elections alone cancelled before its first step changes nothing; reopened after a restart, it waits for a click and
// then ends with the leaders given.
func TestElectionsAloneAreCancelledAndReopened(t *testing.T) {
	k := newRig(t, busy)
	elections := k.electing("t", 2)
	cancelled := k.start(elections)
	if err := k.r.Cancel(k.ctx, "alice", cancelled); err != nil {
		t.Fatal(err)
	}
	if j := k.run(cancelled); j.State != store.MoveCancelled {
		t.Fatalf("%+v", j)
	}
	for _, it := range elections {
		if k.leaderOf(it) == it.After[0] {
			t.Fatalf("a cancelled election was given: %d", it.Partition)
		}
	}
	id := k.start(elections)
	r := New("c1", k.c, k.st, func() *source.Topology { return k.topo }, k.clk, slog.Default()) // a new process
	if err := r.Reopen(k.ctx); err != nil {
		t.Fatal(err)
	}
	k.clk.Advance(time.Hour)
	if err := r.Step(k.ctx); err != nil {
		t.Fatal(err)
	}
	if j := k.job(id); j.State != store.MovePaused || j.Reason != ReasonRestart {
		t.Fatalf("%+v", j)
	}
	k.read()
	if err := r.Resume(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	k.r = r
	if j := k.run(id); j.State != store.MoveDone {
		t.Fatalf("%+v", j)
	}
	for _, it := range elections {
		if l := k.leaderOf(it); l != it.After[0] {
			t.Errorf("partition %d: led by %d, first replica %d", it.Partition, l, it.After[0])
		}
	}
}
