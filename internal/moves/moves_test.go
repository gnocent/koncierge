package moves

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

type rig struct {
	t    *testing.T
	ctx  context.Context
	clk  *clock.Manual
	st   *store.Store
	c    *sim.Cluster
	r    *Runner
	topo *source.Topology
}

func newRig(t *testing.T, topics ...sim.TopicSpec) *rig {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewManual(time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC))
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	c := sim.NewSpec(sim.Spec{Racks: []string{"a", "b", "c"}, MachinesPerRack: 2, BrokersPerMachine: 2, Topics: topics}, clk)
	k := &rig{t: t, ctx: ctx, clk: clk, st: st, c: c}
	k.r = New("c1", c, st, func() *source.Topology { return k.topo }, clk, slog.Default())
	k.read()
	return k
}

// read is a capture.
func (k *rig) read() *source.Topology {
	k.t.Helper()
	topo, err := k.c.Topology(k.ctx)
	if err != nil {
		k.t.Fatal(err)
	}
	k.topo = topo
	return topo
}

// items moves each partition of a topic: its first replica to the next broker
// of its host, which keeps the rule.
func (k *rig) items(topic string) []store.MoveItem {
	k.t.Helper()
	var out []store.MoveItem
	for _, p := range k.read().Topic(topic).Partitions {
		after := slices.Clone(p.Replicas)
		after[0] = sibling(after[0])
		out = append(out, store.MoveItem{Topic: topic, Partition: p.ID, Before: p.Replicas, After: after, Bytes: 1000})
	}
	return out
}

// sibling gives the other broker of a host of two: 1 and 2 share one.
func sibling(id int32) int32 {
	if id%2 == 1 {
		return id + 1
	}
	return id - 1
}

func (k *rig) start(items []store.MoveItem) int64 {
	k.t.Helper()
	id, err := k.r.Start(k.ctx, store.MoveJob{Kind: "placement.move", Target: "t", Actor: "alice", Rate: 1 << 30}, items, k.topo)
	if err != nil {
		k.t.Fatal(err)
	}
	return id
}

func (k *rig) step() {
	k.t.Helper()
	if err := k.r.Step(k.ctx); err != nil {
		k.t.Fatal(err)
	}
}

func (k *rig) job(id int64) store.MoveJob {
	k.t.Helper()
	j, err := k.st.MoveJobByID(k.ctx, "c1", id)
	if err != nil {
		k.t.Fatal(err)
	}
	return j
}

// run steps until the job ends, the time passing.
func (k *rig) run(id int64) store.MoveJob {
	k.t.Helper()
	for range 5000 {
		k.step()
		if j := k.job(id); !j.Active() {
			return j
		}
		k.clk.Advance(Every)
		k.read()
	}
	k.t.Fatalf("the job does not end: %+v", k.job(id))
	return store.MoveJob{}
}

func (k *rig) audited(action string) int {
	k.t.Helper()
	list, err := k.st.Audits(k.ctx, 1000, 0)
	if err != nil {
		k.t.Fatal(err)
	}
	n := 0
	for _, e := range list {
		if e.Action == action {
			n++
		}
	}
	return n
}

func checkClean(t *testing.T, topo *source.Topology, topic string) {
	t.Helper()
	for _, b := range topo.Brokers {
		for _, key := range source.ThrottleKeys[:2] {
			if v, set := b.Config[key]; set {
				t.Errorf("broker %d keeps %s=%s", b.ID, key, v)
			}
		}
	}
	for _, key := range source.ThrottleKeys[2:] {
		if v, set := topo.Topic(topic).Config[key]; set {
			t.Errorf("%s keeps %s=%s", topic, key, v)
		}
	}
}

var busy = sim.TopicSpec{Name: "t", Partitions: 120, RF: 3, RateMsgsPerSec: 4000, MsgBytes: 1000, Age: time.Hour}

func TestJobMovesEverythingAndCleansUp(t *testing.T) {
	k := newRig(t, busy)
	items := k.items("t")
	id := k.start(items)

	k.read()
	seen := false
	for _, b := range k.topo.Brokers {
		seen = seen || b.Config[source.ThrottleKeys[0]] != ""
	}
	if !seen {
		t.Error("no throttle on the brokers before the first lot")
	}
	k.step()
	j := k.job(id)
	if n := j.Counts[store.ItemMoving]; n == 0 || n == len(items) {
		t.Errorf("first lot: %d of %d", n, len(items))
	}
	moving, _ := k.c.ReplicasMoving(k.ctx)
	if len(moving) != j.Counts[store.ItemMoving] {
		t.Errorf("Kafka moves %d, the job says %d", len(moving), j.Counts[store.ItemMoving])
	}
	k.read()
	if v := k.topo.Topic("t").Config[source.ThrottleKeys[3]]; v == "" {
		t.Error("no replica throttled on the topic")
	}
	// The limit of a broker holds at every step.
	for range 2000 {
		k.step()
		k.read()
		in := map[int32]int{}
		for _, p := range k.topo.Topic("t").Partitions {
			for _, a := range p.Adding {
				in[a]++
			}
		}
		for b, n := range in {
			if n > PerBroker {
				t.Fatalf("%d moves into %d", n, b)
			}
		}
		if !k.job(id).Active() {
			break
		}
		k.clk.Advance(Every)
	}
	j = k.job(id)
	if j.State != store.MoveDone || j.Counts[store.ItemDone] != len(items) {
		t.Fatalf("end: %+v", j)
	}
	topo := k.read()
	for i, p := range topo.Topic("t").Partitions {
		if !slices.Equal(p.Replicas, items[i].After) {
			t.Errorf("partition %d: %v, want %v", p.ID, p.Replicas, items[i].After)
		}
	}
	checkClean(t, topo, "t")
	if k.audited("move.started") != 1 || k.audited("move.done") != 1 {
		t.Error("the journal misses the start or the end")
	}
}

func TestOneJobAtATime(t *testing.T) {
	k := newRig(t, busy)
	k.start(k.items("t"))
	if _, err := k.r.Start(k.ctx, store.MoveJob{Kind: "placement.move", Target: "x", Actor: "bob", Rate: 1}, nil, k.topo); !errors.Is(err, store.ErrJobRunning) {
		t.Errorf("second job: %v", err)
	}
}

func TestPauseAndResume(t *testing.T) {
	k := newRig(t, busy)
	id := k.start(k.items("t"))
	k.step()
	if err := k.r.Pause(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	before := k.job(id).Counts
	sent := before[store.ItemMoving] + before[store.ItemDone]
	for range 20 {
		k.clk.Advance(time.Minute)
		k.step()
	}
	j := k.job(id)
	if j.State != store.MovePaused || j.Reason != ReasonOperator {
		t.Fatalf("%+v", j)
	}
	if got := j.Counts[store.ItemMoving] + j.Counts[store.ItemDone]; got != sent {
		t.Errorf("a lot went during the pause: %d then %d", sent, got)
	}
	if j.Counts[store.ItemDone] == 0 {
		t.Error("what Kafka finishes during a pause is not seen")
	}
	if err := k.r.Pause(k.ctx, "alice", id); !errors.Is(err, ErrState) {
		t.Errorf("paused twice: %v", err)
	}
	k.read()
	if err := k.r.Resume(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	if j := k.run(id); j.State != store.MoveDone || j.Counts[store.ItemDone] != 120 {
		t.Errorf("%+v", j)
	}
}

func TestLostBrokerPausesAndResumeAccepts(t *testing.T) {
	k := newRig(t, busy)
	id := k.start(k.items("t"))
	k.step()
	if err := k.c.BrokerDown(12); err != nil {
		t.Fatal(err)
	}
	k.read()
	k.step()
	j := k.job(id)
	if j.State != store.MovePaused || !strings.HasPrefix(j.Reason, ReasonBrokerLost) {
		t.Fatalf("%+v", j)
	}
	if k.audited("move.paused") != 1 {
		t.Error("the pause is not in the journal")
	}
	// Up again and asked to go on: it goes on.
	if err := k.c.BrokerUp(12); err != nil {
		t.Fatal(err)
	}
	k.clk.Advance(10 * time.Minute)
	k.read()
	if err := k.r.Resume(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	if j := k.run(id); j.State != store.MoveDone {
		t.Errorf("%+v", j)
	}
}

func TestUnderMinISRPauses(t *testing.T) {
	k := newRig(t, busy)
	id := k.start(k.items("t"))
	k.step()
	// A whole rack and one more: partitions fall under 2 replicas.
	if err := k.c.RackDown("a"); err != nil {
		t.Fatal(err)
	}
	k.read()
	if err := k.st.SetMoveHealth(k.ctx, id, nil, nil); err != nil { // only the ISR counts here
		t.Fatal(err)
	}
	if err := k.c.BrokerDown(5); err != nil {
		t.Fatal(err)
	}
	k.read()
	k.step()
	if j := k.job(id); j.State != store.MovePaused || !strings.HasPrefix(j.Reason, ReasonUnderMinISR) {
		t.Errorf("%+v", j)
	}
}

func TestRestartWaitsForAClick(t *testing.T) {
	k := newRig(t, busy)
	id := k.start(k.items("t"))
	k.step()
	sent := k.job(id).Counts[store.ItemMoving]
	// A new process.
	r := New("c1", k.c, k.st, func() *source.Topology { return k.topo }, k.clk, slog.Default())
	if err := r.Reopen(k.ctx); err != nil {
		t.Fatal(err)
	}
	k.clk.Advance(time.Hour)
	if err := r.Step(k.ctx); err != nil {
		t.Fatal(err)
	}
	j := k.job(id)
	if j.State != store.MovePaused || j.Reason != ReasonRestart {
		t.Fatalf("%+v", j)
	}
	if j.Counts[store.ItemMoving]+j.Counts[store.ItemDone] != sent {
		t.Errorf("a lot went without a click: %+v", j.Counts)
	}
	k.read()
	if err := r.Resume(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	k.r = r
	if j := k.run(id); j.State != store.MoveDone {
		t.Errorf("%+v", j)
	}
}

func TestCancel(t *testing.T) {
	k := newRig(t, busy)
	items := k.items("t")
	id := k.start(items)
	k.step()
	if err := k.r.Cancel(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	j := k.run(id)
	if j.State != store.MoveCancelled || j.Counts[store.ItemCancelled] != len(items) {
		t.Fatalf("%+v", j)
	}
	if moving, _ := k.c.ReplicasMoving(k.ctx); len(moving) != 0 {
		t.Errorf("still moving: %v", moving)
	}
	topo := k.read()
	for i, p := range topo.Topic("t").Partitions {
		if !slices.Equal(p.Replicas, items[i].Before) {
			t.Errorf("partition %d: %v, want %v", p.ID, p.Replicas, items[i].Before)
		}
	}
	checkClean(t, topo, "t")
	if k.audited("move.cancel") != 1 || k.audited("move.cancelled") != 1 {
		t.Error("the journal misses the cancellation")
	}
	if err := k.r.Resume(k.ctx, "alice", id); !errors.Is(err, ErrState) {
		t.Errorf("resumed a closed job: %v", err)
	}
}

func TestSetRateReachesTheBrokers(t *testing.T) {
	k := newRig(t, busy)
	id := k.start(k.items("t"))
	if err := k.r.SetRate(k.ctx, "alice", id, 7777); err != nil {
		t.Fatal(err)
	}
	k.read()
	found := false
	for _, b := range k.topo.Brokers {
		found = found || b.Config[source.ThrottleKeys[1]] == "7777"
	}
	if !found || k.job(id).Rate != 7777 {
		t.Errorf("rate: %+v", k.job(id))
	}
}

// failing refuses what the test says.
type failing struct {
	source.Source
	clear       bool // the throttle does not come off
	list        bool // the moves cannot be listed
	refuse      map[source.PartitionRef]bool
	unreachable int32 // a broker that takes no configuration
}

func (f *failing) ThrottleBrokers(ctx context.Context, brokers []int32, rate int64) error {
	if f.clear && rate == 0 {
		return errors.New("cluster unreachable")
	}
	if f.unreachable != 0 && slices.Contains(brokers, f.unreachable) {
		return errors.New("broker unreachable")
	}
	return f.Source.ThrottleBrokers(ctx, brokers, rate)
}

func (f *failing) ReplicasMoving(ctx context.Context) ([]source.PartitionRef, error) {
	if f.list {
		return nil, errors.New("controller unreachable")
	}
	return f.Source.ReplicasMoving(ctx)
}

func (f *failing) ReplicasMove(ctx context.Context, moves []source.Move) (map[source.PartitionRef]error, error) {
	var kept []source.Move
	out := map[source.PartitionRef]error{}
	for _, m := range moves {
		if f.refuse[m.PartitionRef] {
			out[m.PartitionRef] = errors.New("refused")
		} else {
			kept = append(kept, m)
		}
	}
	more, err := f.Source.ReplicasMove(ctx, kept)
	for ref, e := range more {
		out[ref] = e
	}
	return out, err
}

func TestAThrottleLeftBehindIsRetried(t *testing.T) {
	k := newRig(t, sim.TopicSpec{Name: "t", Partitions: 2, RF: 3, RateMsgsPerSec: 1, MsgBytes: 1})
	f := &failing{Source: k.c, clear: true}
	k.r.src = f
	id := k.start(k.items("t"))
	for range 100 {
		k.r.Step(k.ctx) // fails at the end: that is the test
		k.clk.Advance(Every)
		k.read()
	}
	j := k.job(id)
	if j.State != store.MoveFinishing || j.Reason == "" {
		t.Fatalf("closed with its throttle on: %+v", j)
	}
	f.clear = false
	k.step()
	if j := k.job(id); j.State != store.MoveDone {
		t.Errorf("%+v", j)
	}
	checkClean(t, k.read(), "t")
}

func TestARefusedPartitionDoesNotStopTheOthers(t *testing.T) {
	k := newRig(t, sim.TopicSpec{Name: "t", Partitions: 4, RF: 3, RateMsgsPerSec: 1, MsgBytes: 1})
	bad := source.PartitionRef{Topic: "t", Partition: 2}
	k.r.src = &failing{Source: k.c, refuse: map[source.PartitionRef]bool{bad: true}}
	id := k.start(k.items("t"))
	j := k.run(id)
	if j.State != store.MoveDone || j.Counts[store.ItemFailed] != 1 || j.Counts[store.ItemDone] != 3 {
		t.Fatalf("%+v", j)
	}
	failed, err := k.st.MoveItems(k.ctx, id, store.ItemFailed, 10, 0)
	if err != nil || len(failed) != 1 || failed[0].Error != "refused" {
		t.Errorf("%+v %v", failed, err)
	}
}

func TestALostControllerIsSaidThenPassed(t *testing.T) {
	k := newRig(t, sim.TopicSpec{Name: "t", Partitions: 2, RF: 3, RateMsgsPerSec: 1, MsgBytes: 1})
	f := &failing{Source: k.c, list: true}
	k.r.src = f
	id := k.start(k.items("t"))
	if err := k.r.Step(k.ctx); err == nil {
		t.Error("nothing said")
	}
	if j := k.job(id); j.State != store.MoveRunning || j.Reason == "" {
		t.Fatalf("%+v", j)
	}
	f.list = false
	if j := k.run(id); j.State != store.MoveDone {
		t.Errorf("%+v", j)
	}
}

func TestAMovedPartitionThatDiffersFails(t *testing.T) {
	k := newRig(t, sim.TopicSpec{Name: "t", Partitions: 1, RF: 3, RateMsgsPerSec: 1, MsgBytes: 1})
	items := k.items("t")
	id := k.start(items)
	k.step()
	k.clk.Advance(time.Hour)
	k.read()
	// Someone else moved it again, by hand.
	other := slices.Clone(items[0].After)
	other[0] = items[0].Before[0]
	if err := k.c.Reassign("t", 0, other); err != nil {
		t.Fatal(err)
	}
	k.clk.Advance(time.Hour)
	k.read()
	if j := k.run(id); j.Counts[store.ItemFailed] != 1 {
		t.Errorf("%+v", j)
	}
}

// A lost broker takes no configuration: a job must neither fail on it nor hang
// at its end.
func TestALostBrokerTakesNoThrottle(t *testing.T) {
	k := newRig(t, busy)
	k.r.src = &failing{Source: k.c, unreachable: 12}
	items := slices.DeleteFunc(k.items("t"), func(it store.MoveItem) bool { return slices.Contains(it.After, 12) })
	if err := k.c.BrokerDown(12); err != nil {
		t.Fatal(err)
	}
	k.read()
	if !slices.ContainsFunc(items, func(it store.MoveItem) bool { return slices.Contains(it.Before, 12) }) {
		t.Fatal("nothing leaves the lost broker")
	}
	id := k.start(items)
	if j := k.run(id); j.State != store.MoveDone {
		t.Errorf("%+v", j)
	}
}

func TestAnErrorKeepsTheReasonOfAPause(t *testing.T) {
	k := newRig(t, sim.TopicSpec{Name: "t", Partitions: 2, RF: 3, RateMsgsPerSec: 1, MsgBytes: 1})
	f := &failing{Source: k.c}
	k.r.src = f
	id := k.start(k.items("t"))
	if err := k.r.Pause(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	f.list = true
	if err := k.r.Step(k.ctx); err == nil {
		t.Error("nothing said")
	}
	if j := k.job(id); j.Reason != ReasonOperator {
		t.Errorf("%+v", j)
	}
}

func TestElectionAtTheEnd(t *testing.T) {
	k := newRig(t, sim.TopicSpec{Name: "t", Partitions: 3, RF: 3, RateMsgsPerSec: 1, MsgBytes: 1})
	var items []store.MoveItem
	for _, p := range k.topo.Topic("t").Partitions {
		to := []int32{p.Replicas[1], p.Replicas[0], p.Replicas[2]}
		items = append(items, store.MoveItem{Topic: "t", Partition: p.ID, Before: p.Replicas, After: to})
	}
	id, err := k.r.Start(k.ctx, store.MoveJob{Kind: "placement.rebalance", Target: "cluster", Actor: "alice", Rate: 1000}, items, k.topo)
	if err != nil {
		t.Fatal(err)
	}
	if j := k.run(id); j.State != store.MoveDone {
		t.Fatalf("%+v", j)
	}
	for i, p := range k.read().Topic("t").Partitions {
		if p.Leader != items[i].After[0] {
			t.Errorf("partition %d led by %d, want %d", p.ID, p.Leader, items[i].After[0])
		}
	}
}

func TestPickLot(t *testing.T) {
	move := func(from, to int32, bytes int64) store.MoveItem {
		return store.MoveItem{Before: []int32{from}, After: []int32{to}, Bytes: bytes}
	}
	var pending []store.MoveItem
	for i := range 20 {
		pending = append(pending, move(1, 2, int64(20-i)))
	}
	pending = append(pending, move(3, 4, 5))
	reorder := store.MoveItem{Before: []int32{1, 2}, After: []int32{2, 1}}
	pending = append(pending, reorder)
	lot := pickLot(pending, []store.MoveItem{move(1, 2, 100)})
	into := 0
	for _, it := range lot {
		if it.After[0] == 2 && len(it.After) == 1 {
			into++
		}
	}
	if into != PerBroker-1 {
		t.Errorf("%d moves into a broker that had one", into)
	}
	if !slices.ContainsFunc(lot, func(it store.MoveItem) bool { return it.After[0] == 4 }) {
		t.Error("a full broker holds back another")
	}
	if !slices.ContainsFunc(lot, func(it store.MoveItem) bool { return len(it.After) == 2 }) {
		t.Error("a change of order waits for no one")
	}
	if lot[1].Bytes != 1 && lot[0].Bytes != 1 {
		t.Errorf("the smallest first: %+v", lot[:2])
	}
}
