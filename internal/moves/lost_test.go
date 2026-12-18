package moves

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// apart keeps the moves that name none of the brokers.
func apart(items []store.MoveItem, brokers ...int32) []store.MoveItem {
	return slices.DeleteFunc(items, func(it store.MoveItem) bool {
		return slices.ContainsFunc(brokers, func(id int32) bool {
			return slices.Contains(it.Before, id) || slices.Contains(it.After, id)
		})
	})
}

// On a large cluster some broker is always restarting: the loss of one that no
// move left to do or going names must not hold the job, nor its return change
// anything.
func TestAJobIgnoresTheLossOfABrokerItDoesNotName(t *testing.T) {
	k := newRig(t, busy)
	items := apart(k.items("t"), 12)
	if len(items) < 20 {
		t.Fatalf("%d moves keep clear of broker 12", len(items))
	}
	id := k.start(items)
	k.step()
	if err := k.c.BrokerDown(12); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		k.clk.Advance(Every)
		k.read()
		k.step()
		if j := k.job(id); j.State != store.MoveRunning || j.Reason != "" {
			t.Fatalf("the loss of a broker the job does not name: %+v", j)
		}
	}
	if w, err := k.r.Waiting(k.ctx); err != nil || w != nil {
		t.Fatalf("the job asks for an operator: %+v, %v", w, err)
	}
	if err := k.c.BrokerUp(12); err != nil {
		t.Fatal(err)
	}
	k.read()
	j := k.run(id)
	if j.State != store.MoveDone || j.Counts[store.ItemDone] != len(items) || j.Reason != "" {
		t.Errorf("%+v", j)
	}
	if k.audited("move.paused") != 0 {
		t.Error("the job was paused")
	}
	checkClean(t, k.read(), "t")
}

// A broker lost since before any lot, that no move names, does not hold the job
// either.
func TestAJobEndsWithABrokerLostThatNoMoveNames(t *testing.T) {
	k := newRig(t, busy)
	items := apart(k.items("t"), 12)
	id := k.start(items)
	if err := k.c.BrokerDown(12); err != nil {
		t.Fatal(err)
	}
	k.read()
	if j := k.run(id); j.State != store.MoveDone || j.Counts[store.ItemDone] != len(items) {
		t.Errorf("%+v", j)
	}
	if k.audited("move.paused") != 0 {
		t.Error("the job was paused")
	}
}

// The loss of a broker that a move left to do names still pauses the job.
func TestAJobPausesOnTheLossOfABrokerItNames(t *testing.T) {
	k := newRig(t, busy)
	items := apart(k.items("t"), 12)
	if !slices.ContainsFunc(items, func(it store.MoveItem) bool { return slices.Contains(it.Before, 1) || slices.Contains(it.After, 1) }) {
		t.Fatal("no move names broker 1")
	}
	id := k.start(items)
	if err := k.c.BrokerDown(1); err != nil {
		t.Fatal(err)
	}
	k.read()
	k.step()
	if j := k.job(id); j.State != store.MovePaused || j.Reason != ReasonBrokerLost+":1" {
		t.Fatalf("%+v", j)
	}
}

// unwell weighs the brokers lost by the moves left to do or going only.
func TestUnwellWeighsTheBrokersOfTheMovesLeft(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC))
	topo := &source.Topology{At: clk.Now().UnixMilli(), Brokers: []source.Broker{{ID: 1}, {ID: 2}, {ID: 3}}}
	r := New("c1", nil, nil, func() *source.Topology { return topo }, clk, slog.Default())
	move := func(before, after []int32) []store.MoveItem {
		return []store.MoveItem{{Topic: "t", Before: before, After: after}}
	}
	alive := move([]int32{1, 2}, []int32{1, 3})
	cases := []struct {
		name            string
		known           []int32 // the brokers there at the start of the job: 4 and 5 are lost since
		pending, moving []store.MoveItem
		want            string
	}{
		{"nothing left", []int32{1, 2, 3, 4, 5}, nil, nil, ""},
		{"only brokers there", []int32{1, 2, 3, 4, 5}, alive, alive, ""},
		{"lost in a move to do", []int32{1, 2, 3, 4, 5}, move([]int32{1, 2}, []int32{1, 4}), nil, "broker_lost:4"},
		{"lost in a move going", []int32{1, 2, 3, 4, 5}, alive, move([]int32{5, 2}, []int32{1, 2}), "broker_lost:5"},
		{"lost in a change of order", []int32{1, 2, 3, 4, 5}, move([]int32{1, 4}, []int32{4, 1}), nil, "broker_lost:4"},
		{"two lost, one named", []int32{1, 2, 3, 4, 5}, move([]int32{1, 5}, []int32{2, 5}), nil, "broker_lost:5"},
		{"lost before the start, accepted", []int32{1, 2, 3}, move([]int32{1, 2}, []int32{1, 4}), nil, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := r.unwell(&store.MoveJob{Brokers: c.known}, c.pending, c.moving); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// A broker lost at the last reading and back since has its throttle taken off
// when the job ends.
func TestAJobTakesTheThrottleOffABrokerBackSinceTheLastReading(t *testing.T) {
	k := newRig(t, busy)
	items := apart(k.items("t"), 12)
	id := k.start(items)
	k.step()
	if err := k.c.BrokerDown(1); err != nil {
		t.Fatal(err)
	}
	k.read()
	if err := k.c.BrokerUp(1); err != nil {
		t.Fatal(err)
	}
	j := k.job(id)
	if err := k.r.finish(k.ctx, &j, store.MoveCancelled); err != nil {
		t.Fatal(err)
	}
	for _, b := range k.read().Brokers {
		for _, key := range source.ThrottleKeys {
			if v := b.Config[key]; v != "" {
				t.Errorf("broker %d keeps %s=%s", b.ID, key, v)
			}
		}
	}
}

// failingTopology cannot read the cluster.
type failingTopology struct{ source.Source }

func (failingTopology) Topology(context.Context) (*source.Topology, error) {
	return nil, errors.New("cluster unreachable")
}

// Without a reading of the cluster at the end, the throttle is not lifted on a
// guess: the job stays, with its reason, to be tried again.
func TestAJobEndsAgainWhenTheClusterCannotBeRead(t *testing.T) {
	k := newRig(t, busy)
	id := k.start(apart(k.items("t"), 12))
	j := k.job(id)
	k.r.src = failingTopology{k.c}
	if err := k.r.finish(k.ctx, &j, store.MoveCancelled); err == nil {
		t.Fatal("no error")
	}
	if got := k.job(id); !got.Active() {
		t.Fatalf("the job ended: %+v", got)
	}
}
