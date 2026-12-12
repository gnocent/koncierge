package moves

import (
	"slices"
	"strconv"
	"testing"

	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

var threeParts = sim.TopicSpec{Name: "t", Partitions: 3, RF: 3, RateMsgsPerSec: 1, MsgBytes: 1}

// shrink takes the last replica off each partition of a topic (a factor of 2 for 3).
func (k *rig) shrink(topic string) []store.MoveItem {
	k.t.Helper()
	var out []store.MoveItem
	for _, p := range k.read().Topic(topic).Partitions {
		out = append(out, store.MoveItem{Topic: topic, Partition: p.ID, Before: p.Replicas, After: slices.Clone(p.Replicas[:len(p.Replicas)-1]), Bytes: 1000})
	}
	return out
}

func (k *rig) startKind(kind, target string, items []store.MoveItem) int64 {
	k.t.Helper()
	id, err := k.r.Start(k.ctx, store.MoveJob{Kind: kind, Target: target, Actor: "alice", Rate: 1 << 30}, items, k.topo)
	if err != nil {
		k.t.Fatal(err)
	}
	return id
}

func (k *rig) failedWith(id int64) []string {
	k.t.Helper()
	failed, err := k.st.MoveItems(k.ctx, id, store.ItemFailed, 100, 0)
	if err != nil {
		k.t.Fatal(err)
	}
	var out []string
	for _, it := range failed {
		out = append(out, it.Error)
	}
	return out
}

func (k *rig) factor(topic string) int {
	return len(k.read().Topic(topic).Partitions[0].Replicas)
}

func TestAJobOfReplicationMayChangeTheFactor(t *testing.T) {
	k := newRig(t, threeParts)
	id := k.startKind(kindReplication, "t", k.shrink("t"))
	if j := k.run(id); j.Counts[store.ItemDone] != 3 || k.factor("t") != 2 {
		t.Fatalf("%+v factor %d", j.Counts, k.factor("t"))
	}
}

func TestAnotherJobMayNotChangeTheFactor(t *testing.T) {
	for _, kind := range []string{"placement.move", "placement.drain", "placement.rebalance", kindRetry} {
		k := newRig(t, threeParts)
		target := "t"
		if kind == kindRetry { // a retry of a move: its origin is not a job of replication
			target = "job:" + itoa(k.run(k.startKind("placement.move", "t", k.items("t"))).ID)
		}
		id := k.startKind(kind, target, k.shrink("t"))
		j := k.run(id)
		if got := k.failedWith(id); j.Counts[store.ItemFailed] != 3 || len(got) != 3 || got[0] != ReasonFactor || k.factor("t") != 3 {
			t.Errorf("%s: %+v %v factor %d", kind, j.Counts, got, k.factor("t"))
		}
	}
}

// An undo and a retry of a job of replication, at any depth, may change the factor back; one of anything else may not.
func TestTheChainOfAnUndoAndARetryDecidesTheFactor(t *testing.T) {
	k := newRig(t, threeParts)
	rep := k.run(k.startKind(kindReplication, "t", k.shrink("t")))
	if k.factor("t") != 2 {
		t.Fatal("not shrunk")
	}
	retry := k.startKind(kindRetry, "job:"+itoa(rep.ID), nil)
	got, err := Origin(k.ctx, k.st, "c1", k.job(retry))
	if err != nil || got != kindReplication {
		t.Fatalf("origin %q %v", got, err)
	}
	k.run(retry)
	undo := k.startKind(kindUndo, "job:"+itoa(retry), nil)
	if got, err := Origin(k.ctx, k.st, "c1", k.job(undo)); err != nil || got != kindReplication {
		t.Fatalf("origin of an undo of a retry %q %v", got, err)
	}
	// The factor grows again through an undo whose origin is a job of replication.
	k2 := newRig(t, threeParts)
	rep2 := k2.run(k2.startKind(kindReplication, "t", k2.shrink("t")))
	var grow []store.MoveItem
	free := int32(0)
	for _, b := range k2.topo.Brokers {
		if !slices.Contains(k2.topo.Topic("t").Partitions[0].Replicas, b.ID) {
			free = b.ID
			break
		}
	}
	for _, p := range k2.read().Topic("t").Partitions {
		grow = append(grow, store.MoveItem{Topic: "t", Partition: p.ID, Before: p.Replicas, After: append(slices.Clone(p.Replicas), free), Bytes: 1000})
	}
	if j := k2.run(k2.startKind(kindUndo, "job:"+itoa(rep2.ID), grow)); j.Counts[store.ItemDone] != 3 || k2.factor("t") != 3 {
		t.Fatalf("undo of replication: %+v factor %d", j.Counts, k2.factor("t"))
	}
}

func TestAMissingLinkTakesTheSafeSide(t *testing.T) {
	k := newRig(t, threeParts)
	id := k.startKind(kindUndo, "job:999", k.shrink("t"))
	if _, err := Origin(k.ctx, k.st, "c1", k.job(id)); err == nil {
		t.Error("an origin for a job that names none")
	}
	k.run(id)
	if got := k.failedWith(id); len(got) != 3 || got[0] != ReasonFactor || k.factor("t") != 3 {
		t.Errorf("%v factor %d", got, k.factor("t"))
	}
	// A target that goes up, or none, is no link either.
	for _, target := range []string{"", "job:abc", "t"} {
		if _, err := Origin(k.ctx, k.st, "c1", store.MoveJob{ID: 5, Kind: kindRetry, Target: target}); err == nil {
			t.Errorf("target %q", target)
		}
	}
}

// What the source gets: the flag only for a move that changes the size, and a source that refuses what is not flagged.
func TestTheSimulatorRefusesAFactorChangeNotSaid(t *testing.T) {
	k := newRig(t, threeParts)
	p := k.read().Topic("t").Partitions[0]
	ref := source.PartitionRef{Topic: "t", Partition: p.ID}
	refused, err := k.c.ReplicasMove(k.ctx, []source.Move{{PartitionRef: ref, Replicas: p.Replicas[:2]}})
	if err != nil || refused[ref] == nil {
		t.Fatalf("%v %v", refused, err)
	}
	refused, err = k.c.ReplicasMove(k.ctx, []source.Move{{PartitionRef: ref, Replicas: p.Replicas[:2], FactorChange: true}})
	if err != nil || len(refused) != 0 {
		t.Fatalf("%v %v", refused, err)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
