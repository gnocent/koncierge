package moves

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// denying refuses for good the throttle of some topics, as a missing right does, the others
// being written: set names those refused when a throttle is set, clear those refused when
// it is taken off. A topic of soft fails for now instead, when it is taken off.
type denying struct {
	source.Source
	set, clear, soft map[string]bool
	asked            []string // the topics asked to have their throttle taken off
}

func (d *denying) ThrottleTopics(ctx context.Context, topics map[string]source.TopicThrottle) error {
	refused := &kafkaclient.TopicsRefused{Topics: map[string]error{}}
	rest := map[string]source.TopicThrottle{}
	for name, t := range topics {
		off := t == source.TopicThrottle{}
		if off {
			d.asked = append(d.asked, name)
		}
		switch {
		case off && d.soft[name]:
			return errors.New("controller unreachable")
		case off && d.clear[name], !off && d.set[name]:
			refused.Topics[name] = errors.New("TOPIC_AUTHORIZATION_FAILED")
		default:
			rest[name] = t
		}
	}
	if err := d.Source.ThrottleTopics(ctx, rest); err != nil {
		return err
	}
	if len(refused.Topics) > 0 {
		return refused
	}
	return nil
}

var small = func(name string) sim.TopicSpec {
	return sim.TopicSpec{Name: name, Partitions: 30, RF: 3, RateMsgsPerSec: 1, MsgBytes: 1}
}

// A job whose throttle on a topic could never be set ends all the same, and is cancelled all
// the same: it takes off only what it put, so that a refusal on a topic it never touched holds
// nothing. The topic that could be throttled is cleaned.
func TestATopicThatNeverTookItsThrottleDoesNotHoldACancellation(t *testing.T) {
	k := newRig(t, small("t"), small("u"))
	d := &denying{Source: k.c, set: map[string]bool{"u": true}, clear: map[string]bool{"u": true}}
	k.r.src = d
	id := k.start(append(k.items("t"), k.items("u")...))
	for range 5 {
		k.r.Step(k.ctx) // the lot cannot go, and the step says why
		k.clk.Advance(Every)
		k.read()
	}
	if j := k.job(id); j.State != store.MoveRunning || j.Reason == "" || j.Counts[store.ItemPending] != 60 {
		t.Fatalf("a lot went, or nothing is said: %+v", j)
	}
	if err := k.r.Cancel(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	j := k.settled(id)
	if j.State != store.MoveCancelled || j.Reason != "" {
		t.Fatalf("%+v", j)
	}
	if slices.Contains(d.asked, "u") {
		t.Error("asked to take off a throttle that was never set")
	}
	topo := k.read()
	checkClean(t, topo, "t")
	checkClean(t, topo, "u")
}

// A throttle that was really set and that Kafka refuses to take off, a right gone meanwhile,
// is neither forgotten nor allowed to hold the job for good: the throttle of the brokers is
// off, and the job ends saying which topics keep theirs, in its reason and in its end.
func TestAThrottleKafkaWillNotTakeOffIsSaidAndHoldsNothing(t *testing.T) {
	k := newRig(t, small("t"), small("u"))
	d := &denying{Source: k.c, clear: map[string]bool{"t": true}}
	k.r.src = d
	items := append(k.items("t"), k.items("u")...)
	id := k.start(items)
	j := k.settled(id)
	if j.State != store.MoveDone || j.Counts[store.ItemDone] != len(items) {
		t.Fatalf("%+v", j)
	}
	if !strings.HasPrefix(j.Reason, ReasonThrottleLeft) || !strings.Contains(j.Reason, "t") || strings.Contains(j.Reason, "u") {
		t.Errorf("reason: %q", j.Reason)
	}
	topo := k.read()
	for _, b := range topo.Brokers {
		for _, key := range source.ThrottleKeys[:2] {
			if v, set := b.Config[key]; set {
				t.Errorf("broker %d keeps %s=%s", b.ID, key, v)
			}
		}
	}
	checkClean(t, topo, "u")
	if topo.Topic("t").Config[source.ThrottleKeys[3]] == "" {
		t.Error("the topic that could not be cleaned has nothing left, and the test proves nothing")
	}
	entries, err := k.st.Audits(k.ctx, 1000, 0)
	if err != nil {
		t.Fatal(err)
	}
	said := false
	for _, e := range entries {
		said = said || (e.Action == "move.done" && strings.Contains(string(e.Details), `"throttle_left":["t"]`))
	}
	if !said {
		t.Errorf("the end of the job does not say which topic keeps its throttle: %+v", entries)
	}
}

// A throttle that fails to come off for now, the controller not answering, is tried again
// until it does: that is a refusal for good only that ends the wait.
func TestAThrottleThatFailsToComeOffForNowIsTriedAgain(t *testing.T) {
	k := newRig(t, small("t"))
	d := &denying{Source: k.c, soft: map[string]bool{"t": true}}
	k.r.src = d
	id := k.start(k.items("t"))
	for range 200 {
		k.r.Step(k.ctx)
		k.clk.Advance(Every)
		k.read()
	}
	if j := k.job(id); j.State != store.MoveFinishing || j.Reason == "" {
		t.Fatalf("%+v", j)
	}
	d.soft = nil
	k.step()
	if j := k.job(id); j.State != store.MoveDone || j.Reason != "" {
		t.Errorf("%+v", j)
	}
	checkClean(t, k.read(), "t")
}

// swapped gives the replicas in another order.
func swapped(ids []int32) []int32 {
	out := slices.Clone(ids)
	out[0], out[1] = out[1], out[0]
	return out
}

// A partition the job never sent is none of its business when it is cancelled: another tool
// changed the order of its replicas, and the job puts nothing back.
func TestACancellationDoesNotReorderAPartitionItNeverSent(t *testing.T) {
	k := newRig(t, busy)
	items := k.items("t")
	id := k.start(items)
	other := swapped(items[0].Before)
	if err := k.c.Reassign("t", 0, other); err != nil {
		t.Fatal(err)
	}
	if err := k.r.Cancel(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	j := k.run(id)
	if j.State != store.MoveCancelled || j.Counts[store.ItemCancelled] != len(items) {
		t.Fatalf("%+v", j)
	}
	if p := k.read().Topic("t").Partitions[0]; !slices.Equal(p.Replicas, other) {
		t.Errorf("the order the job did not give: %v, want %v", p.Replicas, other)
	}
	if k.audited("move.reordered") != 0 {
		t.Error("an order was put back")
	}
}

// What another tool did on a partition the job never sent is not the job's work: it is not
// counted done, however it ended where the job meant to send it.
func TestACancellationCountsNothingDoneThatTheJobNeverSent(t *testing.T) {
	k := newRig(t, busy)
	items := k.items("t")
	id := k.start(items)
	if err := k.c.Reassign("t", 0, items[0].After); err != nil {
		t.Fatal(err)
	}
	k.clk.Advance(time.Hour)
	k.read()
	if err := k.r.Cancel(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	j := k.run(id)
	if j.State != store.MoveCancelled || j.Counts[store.ItemDone] != 0 || j.Counts[store.ItemCancelled] != len(items) {
		t.Errorf("%+v", j)
	}
}

// Nor does a cancellation stop the move of another tool that goes where the job meant to
// send the partition: it is not the move of the job, which never sent it.
func TestACancellationLeavesAMoveOfAnotherToTheSameTarget(t *testing.T) {
	k := newRig(t, busy)
	items := k.items("t")
	id := k.start(items)
	if err := k.c.Reassign("t", 0, items[0].After); err != nil {
		t.Fatal(err)
	}
	if err := k.r.Cancel(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	k.step()
	moving, err := k.c.ReplicasMoving(k.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(moving, source.PartitionRef{Topic: "t", Partition: 0}) {
		t.Error("the move of another tool was cancelled")
	}
}

// A lot of which Kafka took the moves and the answer was lost is put back, with its order;
// and a partition of the same job that was never sent, whose order another tool changed,
// is left as that tool made it.
func TestALostLotIsPutBackAndAPartitionNeverSentIsLeftAlone(t *testing.T) {
	k := newRig(t, busy)
	items := k.items("t")
	k.r.src = &lossy{Source: k.c, move: true}
	id := k.start(items)
	if err := k.r.Step(k.ctx); err == nil {
		t.Fatal("nothing said")
	}
	moving, err := k.c.ReplicasMoving(k.ctx)
	if err != nil || len(moving) == 0 || len(moving) == len(items) {
		t.Fatalf("%d moving of %d: %v", len(moving), len(items), err)
	}
	spare := slices.IndexFunc(items, func(it store.MoveItem) bool { return !slices.Contains(moving, refOf(it)) })
	other := swapped(items[spare].Before)
	if err := k.c.Reassign("t", items[spare].Partition, other); err != nil {
		t.Fatal(err)
	}
	if err := k.r.Cancel(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	if j := k.settled(id); j.State != store.MoveCancelled {
		t.Fatalf("%+v", j)
	}
	if moving, _ := k.c.ReplicasMoving(k.ctx); len(moving) != 0 {
		t.Errorf("moves left without a throttle: %v", moving)
	}
	topo := k.read()
	for _, it := range items {
		want := it.Before
		if it.Partition == items[spare].Partition {
			want = other
		}
		if p := topo.Topic("t").Partitions[it.Partition]; !slices.Equal(p.Replicas, want) {
			t.Errorf("partition %d: %v, want %v", it.Partition, p.Replicas, want)
		}
	}
}

// A partition the job finished stays as it is when the job is cancelled: the order that another tool
// laid on it since is not put back to the one of before.
func TestACancellationDoesNotReorderAPartitionDone(t *testing.T) {
	k := newRig(t, sim.TopicSpec{Name: "t", Partitions: 3, RF: 3, RateMsgsPerSec: 1, MsgBytes: 1})
	var items []store.MoveItem
	for _, p := range k.topo.Topic("t").Partitions {
		to := []int32{p.Replicas[1], p.Replicas[0], p.Replicas[2]}
		items = append(items, store.MoveItem{Topic: "t", Partition: p.ID, Before: p.Replicas, After: to})
	}
	id := k.startKind("placement.leaders", "t", items)
	if err := k.r.Pause(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	if err := k.st.SetMoveItems(k.ctx, id, items[:1], store.ItemDone); err != nil {
		t.Fatal(err)
	}
	done := items[:1]
	other := []int32{done[0].After[2], done[0].After[0], done[0].After[1]}
	if err := k.c.Reassign(done[0].Topic, done[0].Partition, other); err != nil {
		t.Fatal(err)
	}
	if err := k.r.Cancel(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	k.run(id)
	for _, p := range k.read().Topic(done[0].Topic).Partitions {
		if p.ID == done[0].Partition && !slices.Equal(p.Replicas, other) {
			t.Errorf("the order of a partition done was put back: %v, want %v", p.Replicas, other)
		}
	}
}

// A job that is closing takes no more commands on its throttle: the rate is not set on brokers
// that the job is about to release.
func TestTheRateOfAJobBeingCancelledIsRefused(t *testing.T) {
	k := newRig(t, busy)
	id := k.start(k.items("t"))
	if err := k.r.Cancel(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	if err := k.r.SetRate(k.ctx, "alice", id, 5555); !errors.Is(err, ErrState) {
		t.Errorf("rate of a job being cancelled: %v", err)
	}
	if k.job(id).Rate == 5555 || k.audited("move.rate") != 0 {
		t.Error("the rate was changed")
	}
}

// A partition already cancelled is final: the cancellation does not put an order back on it.
func TestACancellationDoesNotReorderAPartitionAlreadyCancelled(t *testing.T) {
	k := newRig(t, sim.TopicSpec{Name: "t", Partitions: 3, RF: 3, RateMsgsPerSec: 1, MsgBytes: 1})
	var items []store.MoveItem
	for _, p := range k.topo.Topic("t").Partitions {
		to := []int32{p.Replicas[1], p.Replicas[0], p.Replicas[2]}
		items = append(items, store.MoveItem{Topic: "t", Partition: p.ID, Before: p.Replicas, After: to})
	}
	rec := &recording{Source: k.c}
	k.r.src = rec
	id := k.startKind("placement.leaders", "t", items)
	if err := k.r.Pause(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	if err := k.st.SetMoveItems(k.ctx, id, items[:1], store.ItemCancelled); err != nil {
		t.Fatal(err)
	}
	other := []int32{items[0].Before[2], items[0].Before[0], items[0].Before[1]}
	if err := k.c.Reassign("t", items[0].Partition, other); err != nil {
		t.Fatal(err)
	}
	rec.sent = nil
	if err := k.r.Cancel(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	k.run(id)
	for _, m := range rec.sent {
		if m.Partition == items[0].Partition {
			t.Errorf("a move was sent on a partition cancelled: %+v", m)
		}
	}
	if p := k.read().Topic("t").Partitions[0]; !slices.Equal(p.Replicas, other) {
		t.Errorf("the order was touched: %v, want %v", p.Replicas, other)
	}
}
