package moves

import (
	"errors"
	"testing"

	"koncierge/internal/store"
)

func intoBroker(lot []store.MoveItem, id int32) int {
	n := 0
	for _, it := range lot {
		if len(it.After) == 1 && it.After[0] == id {
			n++
		}
	}
	return n
}

func manyInto(n int) []store.MoveItem {
	var out []store.MoveItem
	for i := range n {
		out = append(out, store.MoveItem{Partition: int32(i), Before: []int32{1}, After: []int32{2}, Bytes: int64(i + 1)})
	}
	return out
}

// The number of moves at once of a broker is the job's: 2 sends two, 10 sends ten, 0 the usual 5, and the old signature keeps 5.
func TestPickLotForTakesThePerBrokerOfTheJob(t *testing.T) {
	pending := manyInto(30)
	for _, c := range []struct{ per, want int }{{1, 1}, {2, 2}, {5, 5}, {10, 10}, {0, PerBroker}} {
		if got := intoBroker(pickLotFor(pending, nil, c.per), 2); got != c.want {
			t.Errorf("per %d: %d moves into the broker, want %d", c.per, got, c.want)
		}
	}
	if got := intoBroker(pickLotFor(pending, manyInto(1)[:1], 2), 2); got != 1 {
		t.Errorf("one already moving at 2: %d more", got)
	}
	if got := intoBroker(pickLot(pending, nil), 2); got != PerBroker {
		t.Errorf("pickLot: %d", got)
	}
}

// Fewer moves at once, a later end at the pace of the lots; zero reads the usual 5.
func TestETAFollowsThePerBroker(t *testing.T) {
	at := func(per int) float64 {
		e := Estimate(ETAInput{Samples: readings(10, 3000), LeftBytes: 0, LeftParts: 400, BytesKnown: true, PerBroker: per, Now: etaNow})
		return inSeconds(e.EndMs)
	}
	if at(2) <= at(5) || at(10) >= at(5) || at(0) != at(5) {
		t.Errorf("end in %v s at 2, %v at 5, %v at 10, %v at 0", at(2), at(5), at(10), at(0))
	}
}

// The same with bytes left to copy: the end never comes before the lots the partitions left need, and that pace follows the number
// of moves at once as well (a job of many small partitions at 1 is slower than at 10, whatever the speed measured).
func TestETAWithBytesLeftFollowsThePerBroker(t *testing.T) {
	at := func(per int) float64 {
		e := Estimate(ETAInput{Samples: readings(10, 3000), LeftBytes: 1000, LeftParts: 3000, BytesKnown: true, PerBroker: per, Now: etaNow})
		return inSeconds(e.EndMs)
	}
	if at(1) <= at(5) || at(5) <= at(10) || at(0) != at(5) {
		t.Errorf("end in %v s at 1, %v at 5, %v at 10, %v at 0", at(1), at(5), at(10), at(0))
	}
}

// The setting is audited with its before and after, keeps what was sent, is refused for other numbers and once the job is over.
func TestSetPerBrokerChangesTheNextLotsOnly(t *testing.T) {
	k := newRig(t, busy)
	id := k.start(k.items("t"))
	k.step()
	moving, err := k.st.MoveItems(k.ctx, id, store.ItemMoving, 1000, 0)
	if err != nil || len(moving) == 0 {
		t.Fatalf("nothing moving: %v", err)
	}
	if err := k.r.SetPerBroker(k.ctx, "alice", id, 7); !errors.Is(err, ErrPerBroker) {
		t.Errorf("7: %v", err)
	}
	if err := k.r.SetPerBroker(k.ctx, "alice", id, 2); err != nil {
		t.Fatal(err)
	}
	if j := k.job(id); j.PerBroker != 2 {
		t.Errorf("per broker %d", j.PerBroker)
	}
	if after, _ := k.st.MoveItems(k.ctx, id, store.ItemMoving, 1000, 0); len(after) != len(moving) {
		t.Errorf("%d moving before, %d after", len(moving), len(after))
	}
	if k.audited("move.concurrency") != 1 {
		t.Error("the journal misses the change")
	}
	if err := k.r.Pause(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	if err := k.r.SetPerBroker(k.ctx, "alice", id, 10); err != nil {
		t.Errorf("in pause: %v", err)
	}
	if err := k.r.Cancel(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	k.run(id)
	if err := k.r.SetPerBroker(k.ctx, "alice", id, 3); !errors.Is(err, ErrState) {
		t.Errorf("an ended job: %v", err)
	}
}
