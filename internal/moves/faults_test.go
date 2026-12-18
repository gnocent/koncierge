package moves

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// lossy does what it is asked, and loses the answer once.
type lossy struct {
	source.Source
	move, cancel bool
}

func (l *lossy) ReplicasMove(ctx context.Context, moves []source.Move) (map[source.PartitionRef]error, error) {
	refused, err := l.Source.ReplicasMove(ctx, moves)
	if l.move {
		l.move = false
		return nil, errors.New("answer lost")
	}
	return refused, err
}

func (l *lossy) ReplicasCancel(ctx context.Context, parts []source.PartitionRef) (map[source.PartitionRef]error, error) {
	refused, err := l.Source.ReplicasCancel(ctx, parts)
	if l.cancel {
		l.cancel = false
		return nil, errors.New("answer lost")
	}
	return refused, err
}

// settled steps a job to its end, what fails on the way being tried again.
func (k *rig) settled(id int64) store.MoveJob {
	k.t.Helper()
	for range 2000 {
		k.r.Step(k.ctx)
		if j := k.job(id); !j.Active() {
			return j
		}
		k.clk.Advance(Every)
		k.read()
	}
	k.t.Fatalf("the job does not end: %+v", k.job(id))
	return store.MoveJob{}
}

// halfway reaches one broker, then the request dies under it.
type halfway struct {
	source.Source
	cut context.CancelFunc
}

func (h *halfway) ThrottleBrokers(ctx context.Context, brokers []int32, rate int64) error {
	if rate == 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		return h.Source.ThrottleBrokers(ctx, brokers, 0)
	}
	h.Source.ThrottleBrokers(ctx, brokers[:1], rate)
	h.cut()
	return ctx.Err()
}

// A request gone during the start leaves no job that would move without a
// throttle, and no rate on the brokers it reached.
func TestAFailedStartLeavesNothing(t *testing.T) {
	k := newRig(t, busy)
	items := k.items("t")
	ctx, cancel := context.WithCancel(k.ctx)
	k.r.src = &halfway{Source: k.c, cut: cancel}
	if _, err := k.r.Start(ctx, store.MoveJob{Kind: "placement.move", Target: "t", Actor: "alice", Rate: 1 << 20}, items, k.topo); err == nil {
		t.Fatal("no error")
	}
	if job, err := k.st.ActiveMoveJob(k.ctx, "c1"); err != nil || job != nil {
		t.Fatalf("a job stays: %+v, %v", job, err)
	}
	checkClean(t, k.read(), "t")
}

func TestADeletedTopicDoesNotHoldTheJob(t *testing.T) {
	k := newRig(t, sim.TopicSpec{Name: "t", Partitions: 30, RF: 3, RateMsgsPerSec: 1, MsgBytes: 1}, sim.TopicSpec{Name: "u", Partitions: 30, RF: 3, RateMsgsPerSec: 1, MsgBytes: 1})
	id := k.start(append(k.items("t"), k.items("u")...))
	k.step()
	if err := k.c.TopicDelete(k.ctx, "u"); err != nil {
		t.Fatal(err)
	}
	j := k.run(id)
	if j.State != store.MoveDone || j.Counts[store.ItemDone] != 30 || j.Counts[store.ItemFailed] != 30 {
		t.Errorf("%+v", j)
	}
	checkClean(t, k.read(), "t")
}

func TestADeletedTopicDoesNotHoldACancellation(t *testing.T) {
	k := newRig(t, sim.TopicSpec{Name: "t", Partitions: 30, RF: 3, RateMsgsPerSec: 1, MsgBytes: 1}, sim.TopicSpec{Name: "u", Partitions: 30, RF: 3, RateMsgsPerSec: 1, MsgBytes: 1})
	id := k.start(append(k.items("t"), k.items("u")...))
	k.step()
	if err := k.c.TopicDelete(k.ctx, "u"); err != nil {
		t.Fatal(err)
	}
	if err := k.r.Cancel(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	if j := k.run(id); j.State != store.MoveCancelled {
		t.Errorf("%+v", j)
	}
}

func allBack(t *testing.T, topo *source.Topology, items []store.MoveItem) {
	t.Helper()
	for i, p := range topo.Topic("t").Partitions {
		if !slices.Equal(p.Replicas, items[i].Before) {
			t.Errorf("partition %d: %v, want %v", p.ID, p.Replicas, items[i].Before)
		}
	}
}

func TestACancellationWhoseAnswerIsLost(t *testing.T) {
	k := newRig(t, busy)
	items := k.items("t")
	f := &lossy{Source: k.c, cancel: true}
	k.r.src = f
	id := k.start(items)
	k.step()
	if err := k.r.Cancel(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	j := k.settled(id)
	if j.State != store.MoveCancelled || j.Counts[store.ItemCancelled] != len(items) {
		t.Fatalf("%+v", j)
	}
	if moving, _ := k.c.ReplicasMoving(k.ctx); len(moving) != 0 {
		t.Errorf("still moving: %v", moving)
	}
	allBack(t, k.read(), items)
}

// A lot Kafka took, of which nothing was heard, is still the job's to cancel.
func TestALotWhoseAnswerIsLost(t *testing.T) {
	k := newRig(t, busy)
	items := k.items("t")
	f := &lossy{Source: k.c, move: true}
	k.r.src = f
	id := k.start(items)
	if err := k.r.Step(k.ctx); err == nil {
		t.Fatal("nothing said")
	}
	if j := k.job(id); j.Counts[store.ItemPending] != len(items) {
		t.Fatalf("%+v", j)
	}
	if moving, _ := k.c.ReplicasMoving(k.ctx); len(moving) == 0 {
		t.Fatal("Kafka took nothing")
	}
	if err := k.r.Cancel(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	j := k.settled(id)
	if j.State != store.MoveCancelled {
		t.Fatalf("%+v", j)
	}
	if moving, _ := k.c.ReplicasMoving(k.ctx); len(moving) != 0 {
		t.Errorf("moves left without a throttle: %v", moving)
	}
	allBack(t, k.read(), items)
}

// A move that ends just before the cancellation stays where it arrived: sending
// it back would be a whole copy nobody follows.
func TestAMoveFinishedBeforeTheCancellationStays(t *testing.T) {
	k := newRig(t, busy)
	items := k.items("t")
	id := k.start(items)
	k.step()
	sent := k.job(id).Counts[store.ItemMoving]
	k.clk.Advance(time.Hour)
	k.read()
	if err := k.r.Cancel(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	j := k.run(id)
	if j.State != store.MoveCancelled || j.Counts[store.ItemDone] != sent || j.Counts[store.ItemCancelled] != len(items)-sent {
		t.Fatalf("%d sent: %+v", sent, j)
	}
	if moving, _ := k.c.ReplicasMoving(k.ctx); len(moving) != 0 {
		t.Errorf("sent back: %v", moving)
	}
}

// A value of configuration holds 32,767 bytes: a topic of 1,200 partitions must
// not name all those that have moved.
func TestTheThrottleOfATopicStaysShort(t *testing.T) {
	k := newRig(t, sim.TopicSpec{Name: "t", Partitions: 3000, RF: 3, RateMsgsPerSec: 1, MsgBytes: 1})
	id := k.start(k.items("t"))
	longest := 0
	for range 5000 {
		k.step()
		if !k.job(id).Active() {
			break
		}
		k.clk.Advance(time.Minute)
		k.read()
		for _, key := range source.ThrottleKeys[2:] {
			longest = max(longest, len(k.topo.Topic("t").Config[key]))
		}
	}
	if j := k.job(id); j.State != store.MoveDone {
		t.Fatalf("%+v", j)
	}
	if longest == 0 || longest > 1<<12 {
		t.Errorf("%d bytes", longest)
	}
}

// recording keeps the moves sent.
type recording struct {
	source.Source
	sent []source.Move
}

func (r *recording) ReplicasMove(ctx context.Context, moves []source.Move) (map[source.PartitionRef]error, error) {
	r.sent = append(r.sent, moves...)
	return r.Source.ReplicasMove(ctx, moves)
}

// stale pauses a job before its first lot, moves one copy of partition 0 by hand
// meanwhile, then resumes: the move of partition 0 is not sent on replicas it was
// not planned on, it fails and says so, and the others go.
func stale(t *testing.T, k *rig, job store.MoveJob, items []store.MoveItem) {
	t.Helper()
	rec := &recording{Source: k.c}
	k.r.src = rec
	id, err := k.r.Start(k.ctx, job, items, k.topo)
	if err != nil {
		t.Fatal(err)
	}
	if err := k.r.Pause(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	other := slices.Clone(items[0].Before)
	other[2] = sibling(other[2])
	if err := k.c.Reassign("t", 0, other); err != nil {
		t.Fatal(err)
	}
	k.clk.Advance(time.Hour)
	k.read()
	if err := k.r.Resume(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	j := k.run(id)
	if j.State != store.MoveDone || j.Counts[store.ItemFailed] != 1 || j.Counts[store.ItemDone] != len(items)-1 {
		t.Fatalf("%+v", j)
	}
	for _, m := range rec.sent {
		if m.Topic == "t" && m.Partition == 0 {
			t.Errorf("sent on replicas that changed: %v, now %v", m.Replicas, other)
		}
	}
	if p := k.read().Topic("t").Partitions[0]; !slices.Equal(p.Replicas, other) {
		t.Errorf("partition 0: %v, want %v", p.Replicas, other)
	}
	failed, err := k.st.MoveItems(k.ctx, id, store.ItemFailed, 10, 0)
	if err != nil || len(failed) != 1 || failed[0].Partition != 0 || failed[0].Error != "replicas_differ" {
		t.Errorf("%+v %v", failed, err)
	}
}

// A balance of the leaders resumed after a copy moved by hand: its change of
// order would be a copy without a throttle.
func TestAStaleChangeOfOrderIsNotSent(t *testing.T) {
	k := newRig(t, sim.TopicSpec{Name: "t", Partitions: 3, RF: 3, RateMsgsPerSec: 1, MsgBytes: 1})
	var items []store.MoveItem
	for _, p := range k.topo.Topic("t").Partitions {
		to := []int32{p.Replicas[1], p.Replicas[0], p.Replicas[2]}
		items = append(items, store.MoveItem{Topic: "t", Partition: p.ID, Before: p.Replicas, After: to})
	}
	stale(t, k, store.MoveJob{Kind: "placement.leaders", Target: "t", Actor: "alice"}, items)
}

// A move of copies resumed the same way would copy from what nobody chose.
func TestAStaleMoveIsNotSent(t *testing.T) {
	k := newRig(t, sim.TopicSpec{Name: "t", Partitions: 3, RF: 3, RateMsgsPerSec: 1, MsgBytes: 1})
	stale(t, k, store.MoveJob{Kind: "placement.move", Target: "t", Actor: "alice", Rate: 1 << 30}, k.items("t"))
}

func TestAnOldCaptureStopsTheLots(t *testing.T) {
	k := newRig(t, busy)
	id := k.start(k.items("t"))
	k.step()
	k.clk.Advance(staleAfter + time.Second)
	k.step()
	if j := k.job(id); j.State != store.MovePaused || j.Reason != ReasonHealthUnknown {
		t.Errorf("%+v", j)
	}
}

// Partitions back in shape must not hide others that fall.
func TestPartitionsUnderTheirMinimumAreCountedOneByOne(t *testing.T) {
	k := newRig(t, busy)
	id := k.start(k.items("t"))
	var accepted []string
	for i := range 150 {
		accepted = append(accepted, fmt.Sprint("other/", i))
	}
	if err := k.st.SetMoveHealth(k.ctx, id, nil, accepted); err != nil {
		t.Fatal(err)
	}
	if err := k.c.RackDown("a"); err != nil {
		t.Fatal(err)
	}
	if err := k.c.RackDown("b"); err != nil {
		t.Fatal(err)
	}
	k.read()
	k.step()
	if j := k.job(id); j.State != store.MovePaused || !strings.HasPrefix(j.Reason, ReasonUnderMinISR) {
		t.Errorf("%+v", j)
	}
}

func TestAConfigurationNotReadIsStillWatched(t *testing.T) {
	topo := &source.Topology{Topics: []source.Topic{{Name: "t", Partitions: []source.Partition{
		{ID: 0, Replicas: []int32{1, 2, 3}, ISR: []int32{1}},
		{ID: 1, Replicas: []int32{1, 2, 3}, ISR: []int32{1, 2}},
		{ID: 2, Replicas: []int32{1}, ISR: []int32{1}},
	}}}}
	if _, low := Health(topo); !slices.Equal(low, []string{"t/0"}) {
		t.Errorf("%v", low)
	}
}

// Kafka takes an assignment to a broker registered but down, and the move never
// ends: after a pause on a lost broker and a resume, a move into it is not sent
// and holds no slot; the job says why, and goes to its end once it is back.
func TestAMoveIntoALostBrokerWaitsForIt(t *testing.T) {
	k := newRig(t, busy)
	rec := &recording{Source: k.c}
	k.r.src = rec
	items := k.items("t")
	into := 0
	for _, it := range items {
		if slices.Contains(it.After, 12) {
			into++
		}
	}
	id := k.start(items)
	k.step()
	if err := k.c.BrokerDown(12); err != nil {
		t.Fatal(err)
	}
	k.read()
	k.step()
	if j := k.job(id); j.State != store.MovePaused {
		t.Fatalf("%+v", j)
	}
	if err := k.r.Resume(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	sent := len(rec.sent)
	for range 600 {
		k.step()
		k.clk.Advance(Every)
		k.read()
	}
	for _, m := range rec.sent[sent:] {
		if slices.Contains(m.Replicas, 12) {
			t.Errorf("sent into the lost broker: %+v", m)
		}
	}
	j := k.job(id)
	if j.State != store.MoveRunning || j.Counts[store.ItemFailed] != 0 || j.Counts[store.ItemDone] != len(items)-into || j.Counts[store.ItemPending]+j.Counts[store.ItemMoving] != into {
		t.Fatalf("%d into 12: %+v", into, j)
	}
	if w, err := k.r.Waiting(k.ctx); err != nil || w == nil || w.Reason != ReasonBrokerLost+":12" {
		t.Fatalf("nothing said: %+v, %v", w, err)
	}
	if err := k.c.BrokerUp(12); err != nil {
		t.Fatal(err)
	}
	k.clk.Advance(time.Minute)
	k.read()
	if j := k.run(id); j.State != store.MoveDone || j.Counts[store.ItemDone] != len(items) {
		t.Errorf("%+v", j)
	}
}

// A cancellation stops what the job sent, not a move another tool started on a
// partition the job had not reached.
func TestACancellationLeavesTheMovesOfOthers(t *testing.T) {
	k := newRig(t, busy)
	items := k.items("t")
	id := k.start(items)
	other := slices.Clone(items[0].Before)
	other[2] = sibling(other[2])
	if err := k.c.Reassign("t", 0, other); err != nil {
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
	p := k.read().Topic("t").Partitions[0]
	if !slices.Contains(moving, source.PartitionRef{Topic: "t", Partition: 0}) && !sameBrokers(p.Replicas, other) {
		t.Errorf("the move of another was cancelled: %v, want %v", p.Replicas, other)
	}
	if j := k.job(id); j.State != store.MoveCancelled || j.Counts[store.ItemCancelled] != len(items)-1 {
		t.Errorf("%+v", j)
	}
}

// The throttle of a start is set on the brokers of the topology its plan was
// made on, not on an older capture: a broker back since gets its rate, and one
// gone since is not asked.
func TestAStartThrottlesTheBrokersOfItsPlan(t *testing.T) {
	t.Run("back", func(t *testing.T) {
		k := newRig(t, busy)
		items := k.items("t")
		if err := k.c.BrokerDown(12); err != nil {
			t.Fatal(err)
		}
		k.read()
		if err := k.c.BrokerUp(12); err != nil {
			t.Fatal(err)
		}
		fresh, err := k.c.Topology(k.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := k.r.Start(k.ctx, store.MoveJob{Kind: "placement.move", Target: "t", Actor: "alice", Rate: 1 << 30}, items, fresh); err != nil {
			t.Fatal(err)
		}
		for _, b := range k.read().Brokers {
			if b.ID == 12 && b.Config[source.ThrottleKeys[1]] == "" {
				t.Error("no rate on the broker back")
			}
		}
	})
	t.Run("gone", func(t *testing.T) {
		k := newRig(t, busy)
		items := slices.DeleteFunc(k.items("t"), func(it store.MoveItem) bool { return slices.Contains(it.After, 12) })
		if err := k.c.BrokerDown(12); err != nil {
			t.Fatal(err)
		}
		fresh, err := k.c.Topology(k.ctx)
		if err != nil {
			t.Fatal(err)
		}
		k.r.src = &failing{Source: k.c, unreachable: 12}
		if _, err := k.r.Start(k.ctx, store.MoveJob{Kind: "placement.move", Target: "t", Actor: "alice", Rate: 1 << 30}, items, fresh); err != nil {
			t.Error(err)
		}
	})
}

// A value of configuration holds 32,767 bytes: a lot on many brokers stops
// before the throttle of its topic would exceed it, other topics going on.
func TestALotKeepsTheThrottleOfItsTopicShort(t *testing.T) {
	move := func(topic string, i int32) store.MoveItem {
		return store.MoveItem{Topic: topic, Partition: 100000 + i, Before: []int32{1000 + i, 3000 + i, 5000 + i}, After: []int32{2000 + i, 3000 + i, 5000 + i}, Bytes: 1}
	}
	var pending, moving []store.MoveItem
	for i := range int32(2000) {
		if i < 100 {
			moving = append(moving, move("big", i))
		} else {
			pending = append(pending, move("big", i))
		}
	}
	for i := range int32(10) {
		pending = append(pending, move("small", 7000+i))
	}
	lot := pickLot(pending, moving)
	small := 0
	for _, it := range lot {
		if it.Topic == "small" {
			small++
		}
	}
	if small != 10 || len(lot) == small {
		t.Errorf("%d of small, %d in all", small, len(lot))
	}
	for topic, v := range throttled(slices.Concat(moving, lot)) {
		if len(v.Leader) > valueBytes || len(v.Follower) > valueBytes {
			t.Errorf("%s: %d and %d bytes", topic, len(v.Leader), len(v.Follower))
		}
	}
}

// orderRefused refuses the moves that put an order back, those of the partitions that it names.
type orderRefused struct {
	source.Source
	parts map[int32]bool
}

func (o orderRefused) ReplicasMove(ctx context.Context, moves []source.Move) (map[source.PartitionRef]error, error) {
	out := map[source.PartitionRef]error{}
	var kept []source.Move
	for _, m := range moves {
		if o.parts[m.Partition] {
			out[m.PartitionRef] = errors.New("refused")
		} else {
			kept = append(kept, m)
		}
	}
	more, err := o.Source.ReplicasMove(ctx, kept)
	for ref, e := range more {
		out[ref] = e
	}
	return out, err
}

// The order that Kafka refuses to put back is named in the journal and not counted, and the
// cancellation ends all the same.
func TestARefusedOrderIsNamedAndTheCancellationEnds(t *testing.T) {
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
	if err := k.st.SetMoveItems(k.ctx, id, items[:2], store.ItemMoving); err != nil {
		t.Fatal(err)
	}
	for _, it := range items[:2] {
		other := []int32{it.Before[2], it.Before[0], it.Before[1]}
		if err := k.c.Reassign("t", it.Partition, other); err != nil {
			t.Fatal(err)
		}
	}
	k.r.src = orderRefused{Source: k.c, parts: map[int32]bool{items[0].Partition: true}}
	if err := k.r.Cancel(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	if j := k.run(id); j.State != store.MoveCancelled {
		t.Fatalf("%+v", j)
	}
	list, err := k.st.Audits(k.ctx, 1000, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range list {
		if e.Action != "move.reordered" {
			continue
		}
		found = true
		var d struct {
			Partitions int      `json:"partitions"`
			Refused    []string `json:"refused"`
		}
		if err := json.Unmarshal(e.Details, &d); err != nil {
			t.Fatal(err)
		}
		if d.Partitions != 1 || len(d.Refused) != 1 || d.Refused[0] != source.PartitionKey("t", items[0].Partition) {
			t.Errorf("journal: %s", e.Details)
		}
	}
	if !found {
		t.Error("no move.reordered in the journal")
	}
}

// orderDown fails the order of the partitions as a whole while down is set.
type orderDown struct {
	source.Source
	down *bool
}

func (o orderDown) ReplicasMove(ctx context.Context, moves []source.Move) (map[source.PartitionRef]error, error) {
	if *o.down {
		return nil, errors.New("controller unreachable")
	}
	return o.Source.ReplicasMove(ctx, moves)
}

// A request for the orders that fails as a whole puts nothing back and counts 0 in the journal, and the items stay as they were:
// the next step puts the order back, and only then are they cancelled.
func TestAnOrderThatFailsAsAWholeIsDoneAgainByTheNextStep(t *testing.T) {
	k := newRig(t, sim.TopicSpec{Name: "t", Partitions: 2, RF: 3, RateMsgsPerSec: 1, MsgBytes: 1})
	var items []store.MoveItem
	for _, p := range k.topo.Topic("t").Partitions {
		to := []int32{p.Replicas[1], p.Replicas[0], p.Replicas[2]}
		items = append(items, store.MoveItem{Topic: "t", Partition: p.ID, Before: p.Replicas, After: to})
	}
	id := k.startKind("placement.leaders", "t", items)
	if err := k.r.Pause(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	if err := k.st.SetMoveItems(k.ctx, id, items, store.ItemMoving); err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		other := []int32{it.Before[2], it.Before[0], it.Before[1]}
		if err := k.c.Reassign("t", it.Partition, other); err != nil {
			t.Fatal(err)
		}
	}
	down := true
	k.r.src = orderDown{Source: k.c, down: &down}
	if err := k.r.Cancel(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := k.r.Step(k.ctx); err == nil {
			t.Fatal("the step does not say the order failed")
		}
		k.clk.Advance(Every)
		k.read()
	}
	if j := k.job(id); !j.Active() || j.Counts[store.ItemCancelled] != 0 {
		t.Fatalf("an order that did not leave ends the job or cancels its items: %+v", j)
	}
	list, err := k.st.Audits(k.ctx, 1000, 0)
	if err != nil {
		t.Fatal(err)
	}
	failures := 0
	for _, e := range list {
		if e.Action != "move.reordered" {
			continue
		}
		var d struct {
			Partitions int    `json:"partitions"`
			Error      string `json:"error"`
		}
		if err := json.Unmarshal(e.Details, &d); err != nil {
			t.Fatal(err)
		}
		if d.Partitions != 0 || d.Error == "" {
			t.Errorf("journal: %s", e.Details)
		}
		failures++
	}
	if failures != 1 {
		t.Errorf("three steps that fail with the same error journal it %d times, want once", failures)
	}
	down = false
	if j := k.run(id); j.State != store.MoveCancelled || j.Counts[store.ItemCancelled] != len(items) {
		t.Fatalf("%+v", j)
	}
	for _, it := range items {
		if p := k.read().Topic("t").Partitions[it.Partition]; !slices.Equal(p.Replicas, it.Before) {
			t.Errorf("partition %d: order %v, want %v", it.Partition, p.Replicas, it.Before)
		}
	}
}
