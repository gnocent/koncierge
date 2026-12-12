package moves

import (
	"context"
	"errors"
	"slices"
	"testing"

	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// A reassignment by someone else that starts and ends between the last capture
// and the lot leaves the capture as the plan saw it: the lot must read the
// topics itself, and refuse what moved.
func TestAReassignmentSinceTheCaptureFailsTheMove(t *testing.T) {
	k := newRig(t, sim.TopicSpec{Name: "t", Partitions: 1, RF: 3, RateMsgsPerSec: 1, MsgBytes: 1})
	items := k.items("t")
	id := k.start(items)
	// Someone else moves it to a broker the plan knows nothing of; no capture is
	// taken, the one the job has is a minute old.
	other := slices.Clone(items[0].Before)
	for _, b := range k.topo.Brokers {
		if !slices.Contains(items[0].Before, b.ID) && !slices.Contains(items[0].After, b.ID) {
			other[0] = b.ID
			break
		}
	}
	if err := k.c.Reassign("t", 0, other); err != nil {
		t.Fatal(err)
	}
	k.step()
	if j := k.job(id); j.Counts[store.ItemFailed] != 1 || j.Counts[store.ItemMoving] != 0 {
		t.Fatalf("%+v", j)
	}
	failed, err := k.st.MoveItems(k.ctx, id, store.ItemFailed, 10, 0)
	if err != nil || len(failed) != 1 || failed[0].Error != "replicas_differ" {
		t.Errorf("%+v %v", failed, err)
	}
}

// topicFails is a source whose direct reading of a topic does not come.
type topicFails struct{ source.Source }

func (topicFails) Topic(context.Context, string) (*source.Topic, error) {
	return nil, errors.New("broker unreachable")
}

// A topic that cannot be read is not a topic that has not changed: nothing is
// sent, the error is said, and the next step tries again.
func TestALotWaitsWhenItsTopicsCannotBeRead(t *testing.T) {
	k := newRig(t, sim.TopicSpec{Name: "t", Partitions: 2, RF: 3, RateMsgsPerSec: 1, MsgBytes: 1})
	k.r.src = topicFails{k.c}
	id := k.start(k.items("t"))
	if err := k.r.Step(k.ctx); err == nil {
		t.Error("nothing said")
	}
	if j := k.job(id); j.State != store.MoveRunning || j.Reason == "" || j.Counts[store.ItemPending] != 2 {
		t.Fatalf("%+v", j)
	}
	if moving, err := k.c.ReplicasMoving(k.ctx); err != nil || len(moving) != 0 {
		t.Errorf("sent: %v %v", moving, err)
	}
	k.r.src = k.c
	if j := k.run(id); j.State != store.MoveDone {
		t.Errorf("%+v", j)
	}
}

// replicasRead is a source whose direct reading of a topic gives fixed replicas.
type replicasRead struct {
	source.Source
	replicas []int32
	isr      []int32
}

func (s replicasRead) Topic(_ context.Context, name string) (*source.Topic, error) {
	return &source.Topic{Name: name, Partitions: []source.Partition{{ID: 0, Replicas: s.replicas, ISR: s.isr}}}, nil
}

// The replicas of the plan and those it sends to together are a move of ours
// only for a partition already sent once, whose answer was lost. For one never
// sent they are a move of another tool (here 1,2,3 to 4,2,3 while the plan goes
// to 1,2,4): the lot must not go.
func TestTheUnionOfThePlanAndItsTargetIsOursOnlyOnceSent(t *testing.T) {
	cases := []struct {
		name    string
		reached int
		live    []int32
		kept    bool
	}{
		{"never sent, the plan", store.ReachNone, []int32{1, 2, 3}, true},
		{"never sent, the target", store.ReachNone, []int32{1, 2, 4}, true},
		{"never sent, the union: another tool", store.ReachNone, []int32{1, 2, 3, 4}, false},
		{"sent once, the union: ours, answer lost", store.ReachSent, []int32{1, 2, 3, 4}, true},
		{"sent once, another set", store.ReachSent, []int32{1, 2, 3, 5}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := &Runner{src: replicasRead{replicas: c.live}}
			it := store.MoveItem{Topic: "t", Before: []int32{1, 2, 3}, After: []int32{1, 2, 4}, Reached: c.reached}
			kept, failed, err := r.unchangedLive(context.Background(), []store.MoveItem{it})
			if err != nil {
				t.Fatal(err)
			}
			if c.kept && (len(kept) != 1 || len(failed) != 0) || !c.kept && (len(kept) != 0 || len(failed) != 1 || failed[0].Error != "replicas_differ") {
				t.Errorf("kept %+v failed %+v", kept, failed)
			}
		})
	}
}

// A change of order goes only on the exact order of the plan, with its new first replica in
// sync; the order already laid is done. Another order (a third party, after a pause) is not
// overwritten.
func TestAReorderGoesOnTheExactOrderAndAFirstInSync(t *testing.T) {
	cases := []struct {
		name string
		live []int32
		isr  []int32
		err  string
	}{
		{"the order of the plan, first in sync", []int32{1, 2, 3}, []int32{1, 2, 3}, ""},
		{"already laid", []int32{2, 1, 3}, []int32{1, 2, 3}, ""},
		{"another order by a third party", []int32{3, 1, 2}, []int32{1, 2, 3}, "replicas_differ"},
		{"first out of sync", []int32{1, 2, 3}, []int32{1, 3}, "first_not_in_sync"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := &Runner{src: replicasRead{replicas: c.live, isr: c.isr}}
			it := store.MoveItem{Topic: "t", Before: []int32{1, 2, 3}, After: []int32{2, 1, 3}}
			kept, failed, err := r.unchangedLive(context.Background(), []store.MoveItem{it})
			if err != nil {
				t.Fatal(err)
			}
			if c.err == "" && (len(kept) != 1 || len(failed) != 0) || c.err != "" && (len(kept) != 0 || len(failed) != 1 || failed[0].Error != c.err) {
				t.Errorf("kept %+v failed %+v", kept, failed)
			}
		})
	}
}
