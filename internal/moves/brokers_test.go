package moves

import (
	"sort"
	"testing"
	"time"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

func topoLed(leaders map[string]int32) *source.Topology {
	t := &source.Topology{}
	for name, l := range leaders {
		t.Topics = append(t.Topics, source.Topic{Name: name, Partitions: []source.Partition{{ID: 0, Leader: l}}})
	}
	sort.Slice(t.Topics, func(i, j int) bool { return t.Topics[i].Name < t.Topics[j].Name })
	return t
}

func load(loads []BrokerLoad, id int32) BrokerLoad {
	for _, l := range loads {
		if l.Broker == id {
			return l
		}
	}
	return BrokerLoad{Broker: id}
}

func mv(topic string, before, after []int32, bytes int64, state string) store.MoveItem {
	return store.MoveItem{Topic: topic, Partition: 0, Before: before, After: after, Bytes: bytes, State: state}
}

// Factor 2 to 3: the broker that gets the replica receives without giving; the leader, who serves the copy, sends.
func TestBrokerLoadsFactorUp(t *testing.T) {
	loads, unknown := BrokerLoads([]store.MoveItem{mv("a", []int32{1, 2}, []int32{1, 2, 3}, 900, store.ItemPending)}, nil, topoLed(map[string]int32{"a": 2}))
	if l := load(loads, 3); l.ReceiveBytes != 900 || l.SendBytes != 0 || l.Receiving != 0 {
		t.Errorf("3: %+v", l)
	}
	if l := load(loads, 2); l.SendBytes != 900 || l.ReceiveBytes != 0 {
		t.Errorf("2: %+v", l)
	}
	if len(loads) != 2 || unknown != 0 {
		t.Errorf("%+v %d", loads, unknown)
	}
}

// A drain: the broker gives a replica, receives none; the places taken are those of the moves sent.
func TestBrokerLoadsDrainAndPlaces(t *testing.T) {
	items := []store.MoveItem{
		mv("a", []int32{1}, []int32{2}, 100, store.ItemMoving),
		mv("b", []int32{1}, []int32{3}, 100, store.ItemPending),
		mv("c", []int32{1}, []int32{2}, 100, store.ItemDone),
	}
	by := map[source.PartitionRef]int64{{Topic: "a", Partition: 0}: 40}
	loads, _ := BrokerLoads(items, by, topoLed(map[string]int32{"a": 1, "b": 1, "c": 1}))
	one := load(loads, 1)
	if one.Giving != 1 || one.Receiving != 0 || one.ReceiveBytes != 0 || one.SendBytes != 60+100 {
		t.Errorf("1: %+v", one)
	}
	if two := load(loads, 2); two.Receiving != 1 || two.ReceiveBytes != 60 {
		t.Errorf("2 (copied 40 of 100, the done one not counted): %+v", two)
	}
	if three := load(loads, 3); three.Receiving != 0 || three.ReceiveBytes != 100 {
		t.Errorf("3 (waiting): %+v", three)
	}
}

// What was copied is bounded: more than planned leaves nothing, never a negative figure.
func TestBrokerLoadsCopiedIsBounded(t *testing.T) {
	by := map[source.PartitionRef]int64{{Topic: "a", Partition: 0}: 5000}
	loads, _ := BrokerLoads([]store.MoveItem{mv("a", []int32{1}, []int32{2}, 100, store.ItemMoving)}, by, topoLed(map[string]int32{"a": 1}))
	if l := load(loads, 2); l.ReceiveBytes != 0 || l.Receiving != 1 {
		t.Errorf("%+v", l)
	}
	if l := load(loads, 1); l.SendBytes != 0 {
		t.Errorf("%+v", l)
	}
}

// A leader the capture does not say: the bytes are to send, from nobody known, and said so. Broker 0 is a broker.
func TestBrokerLoadsLeaderUnknown(t *testing.T) {
	items := []store.MoveItem{
		mv("a", []int32{1}, []int32{2}, 100, store.ItemPending),
		mv("gone", []int32{1}, []int32{2}, 70, store.ItemPending),
		mv("zero", []int32{4}, []int32{5}, 10, store.ItemPending),
	}
	loads, unknown := BrokerLoads(items, nil, topoLed(map[string]int32{"a": -1, "zero": 0}))
	if unknown != 170 {
		t.Errorf("unknown %d", unknown)
	}
	if l := load(loads, 0); l.SendBytes != 10 {
		t.Errorf("broker 0: %+v", l)
	}
	if _, unknown := BrokerLoads(items, nil, nil); unknown != 180 {
		t.Errorf("no capture: %d", unknown)
	}
}

// A balance of the leaders copies nothing and takes no place: no broker is listed.
func TestBrokerLoadsOfALeadersJobIsEmpty(t *testing.T) {
	loads, unknown := BrokerLoads([]store.MoveItem{mv("a", []int32{1, 2}, []int32{2, 1}, 0, store.ItemPending)}, nil, topoLed(map[string]int32{"a": 1}))
	if len(loads) != 0 || unknown != 0 {
		t.Errorf("%+v %d", loads, unknown)
	}
}

// Two replicas that arrive share what is left evenly; the leader sends all of it.
func TestBrokerLoadsTwoReceivers(t *testing.T) {
	loads, _ := BrokerLoads([]store.MoveItem{mv("a", []int32{1}, []int32{1, 2, 3}, 200, store.ItemPending)}, nil, topoLed(map[string]int32{"a": 1}))
	if load(loads, 2).ReceiveBytes != 100 || load(loads, 3).ReceiveBytes != 100 || load(loads, 1).SendBytes != 200 {
		t.Errorf("%+v", loads)
	}
}

// The runner reads the store and its last capture only: the source is never asked. No constant of time nor of memory: what is proved
// is a ratio inside this process. A request to the cluster for each partition would cost, for each, at least what one read of one row
// of the store costs; and the time of a read of 5,000 partitions stays near ten times that of 500 (linear), far from the 40 times
// of a cost that grows with the square.
func TestRunnerLoadsAsksNothingOfTheCluster(t *testing.T) {
	k := newRig(t, busy)
	job := func(k *rig, n int) int64 {
		var items []store.MoveItem
		for i := range n {
			items = append(items, store.MoveItem{Topic: "big", Partition: int32(i), Before: []int32{1, 3}, After: []int32{2, 3}, Bytes: 1000})
		}
		id, err := k.st.CreateMoveJob(k.ctx, store.MoveJob{Cluster: "c1", Kind: "placement.move", Target: "t", Actor: "a", Rate: 1}, items)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	// One job at a time on a cluster: the small one has a rig of its own.
	other := newRig(t, busy)
	small, id := job(other, 500), job(k, 5000)
	// A source that has nothing to answer with: a call to the cluster would panic.
	k.r.src, other.r.src = source.Source(nil), source.Source(nil)
	loadsOf := func(k *rig, id int64) []BrokerLoad {
		loads, _, err := k.r.Loads(k.ctx, k.job(id), nil)
		if err != nil {
			t.Fatal(err)
		}
		return loads
	}
	loads := loadsOf(k, id)
	if len(loads) != 1 {
		t.Fatalf("%+v", loads)
	}
	if l := load(loads, 2); l.ReceiveBytes != 5_000_000 {
		t.Errorf("%+v", l)
	}
	// What one read of one row costs, in allocations: the least a request for each partition would add for each of them.
	oneRow := testing.AllocsPerRun(5, func() {
		if _, err := k.st.MoveItems(k.ctx, id, store.ItemPending, 1, 0); err != nil {
			t.Fatal(err)
		}
	})
	job5000 := k.job(id)
	whole := testing.AllocsPerRun(3, func() {
		if _, _, err := k.r.Loads(k.ctx, job5000, nil); err != nil {
			t.Fatal(err)
		}
	})
	// What Loads reads of the store is the same read as this one (its rows are the plan); what it adds for each partition, beyond that
	// read, stays under half of one read of one row: a request to the cluster for each partition would add at least a whole one.
	readAll := testing.AllocsPerRun(3, func() {
		for _, state := range []string{store.ItemPending, store.ItemMoving} {
			if _, err := k.st.MoveItems(k.ctx, id, state, 1<<30, 0); err != nil {
				t.Fatal(err)
			}
		}
	})
	// A read of one row costs the row (what the whole read also pays for each) plus the request: only the request is what a read row by row
	// adds, so half of that is the limit (a read replaced by one row at a time adds exactly the request, never a half).
	perRow := readAll / 5000
	if each, limit := (whole-readAll)/5000, (oneRow-perRow)/2; each >= limit {
		t.Errorf("%.2f allocations for each partition waiting beyond the read of the store, limit %.2f (one read of one row %.0f, one row of a whole read %.2f): the read grows with the partitions", each, limit, oneRow, perRow)
	}
	// The time, the best of three on each size, in the same process.
	best := func(k *rig, id int64) time.Duration {
		out := time.Duration(1<<63 - 1)
		for range 3 {
			before := time.Now()
			loadsOf(k, id)
			out = min(out, time.Since(before))
		}
		return max(out, time.Microsecond)
	}
	t500, t5000 := best(other, small), best(k, id)
	t.Logf("500 partitions waiting: %v, 5000: %v", t500, t5000)
	if t5000 > 40*t500 {
		t.Errorf("5000 partitions waiting took %v, 500 took %v: more than 40 times", t5000, t500)
	}
	if err := k.st.SetMoveState(k.ctx, id, store.MoveCancelled, ""); err != nil {
		t.Fatal(err)
	}
	if loads, _, _ := k.r.Loads(k.ctx, k.job(id), nil); loads != nil {
		t.Errorf("a job that is over: %+v", loads)
	}
}
