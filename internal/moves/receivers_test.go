package moves

import (
	"testing"
	"time"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

func TestReceiversOf(t *testing.T) {
	const base = int64(1_000_000)
	at := func(i int) int64 { return base + int64(i)*60_000 }
	item := func(p int32, state string, bytes int64, to ...int32) store.MoveItem {
		return store.MoveItem{Topic: "t", Partition: p, Before: []int32{1}, After: to, Bytes: bytes, State: state}
	}
	items := []store.MoveItem{
		item(0, store.ItemMoving, 200_000, 2, 3), // two arrivals: 100,000 each
		item(1, store.ItemDone, 1000, 4),
		item(2, store.ItemPending, 500, 5),
		item(3, store.ItemMoving, 100_000, 6),
		item(4, store.ItemMoving, 100_000, 9), // not in the capture
		item(5, store.ItemMoving, 100_000, 7), // no reading yet
		item(6, store.ItemMoving, 100_000, 8),
		item(7, store.ItemFailed, 700, 3),
	}
	topo := &source.Topology{LogDirsEvery: 60_000, LogDirsKept: []int32{6}}
	for id := range int32(8) {
		topo.Brokers = append(topo.Brokers, source.Broker{ID: id + 1, Host: "h", Rack: "r"})
	}
	topo.Topics = []source.Topic{{Name: "t", Partitions: []source.Partition{{ID: 0, Replicas: []int32{1, 2, 3}}}},
		{Name: "u", Partitions: []source.Partition{{ID: 0, Replicas: []int32{3}}}}}
	// Per minute at a throttle of 100 bytes/s: capped at 5,400, slow at 3,000, free at 4,500.
	speed := map[int32]int64{2: 5400, 3: 3000, 8: 4500}
	part := map[int32]int32{2: 0, 3: 0, 8: 6}
	var samples []store.MoveSample
	var rows []store.MoveBrokerSample
	for i := range 4 {
		samples = append(samples, store.MoveSample{At: at(i), Running: true, Receivers: 6, Rate: 100})
		for _, b := range []int32{2, 3, 8} {
			rows = append(rows, store.MoveBrokerSample{At: at(i), Broker: b, Copied: int64(i) * speed[b]})
		}
		if i < 2 {
			rows = append(rows, store.MoveBrokerSample{At: at(i), Broker: 4, Copied: int64(i) * 1000})
		}
		rows = append(rows, store.MoveBrokerSample{At: at(i), Broker: 6, Copied: int64(i), Muted: i == 3})
	}
	for b, p := range part {
		topo.ReplicaSizes = append(topo.ReplicaSizes, source.ReplicaSize{Topic: "t", Partition: p, Broker: b, Size: 3 * speed[b]})
	}
	in := ReceiversInput{Job: store.MoveJob{State: store.MoveRunning, Rate: 100}, Items: items, Topo: topo, Samples: samples, Rows: rows,
		Now: time.UnixMilli(at(3) + 10_000)}
	got := map[int32]Receiver{}
	for _, r := range ReceiversOf(in) {
		got[r.Broker] = r
	}
	if len(got) != 8 {
		t.Fatalf("receivers: %+v", got)
	}
	for id, pace := range map[int32]string{2: PaceCapped, 3: PaceSlow, 8: PaceFree} {
		r := got[id]
		if r.State != ETARunning || r.Pace != pace || r.Rate != float64(speed[id])/60 || r.EndMs <= in.Now.UnixMilli() || r.CopiedBytes != 3*speed[id] || r.TotalBytes != 100_000 {
			t.Errorf("broker %d: %+v", id, r)
		}
	}
	if r := got[3]; r.Partitions != 2 || r.Failed != 1 || r.Moving != 1 || r.Fresh {
		t.Errorf("two items, another replica: %+v", r)
	}
	if !got[2].Fresh || got[2].Host != "h" || got[2].Lost {
		t.Errorf("a new broker: %+v", got[2])
	}
	if r := got[4]; r.EndedMs != at(1) || r.State != "" || r.CopiedBytes != 1000 || r.Done != 1 {
		t.Errorf("finished: %+v", r)
	}
	for id, state := range map[int32]string{5: ETAWaiting, 6: ETAPartial, 9: ETAPartial, 7: ETAMeasuring} {
		if r := got[id]; r.State != state || r.Rate != 0 || r.EndMs != 0 || r.Pace != "" || r.Lost != (id == 9) {
			t.Errorf("broker %d: %+v, want %s", id, r, state)
		}
	}
}

// A replica past its planned size leaves nothing to count, though it is still copied: no end is said.
func TestReceiverPastItsPlannedSizeHasNoEnd(t *testing.T) {
	const base = int64(1_000_000)
	topo := &source.Topology{LogDirsEvery: 60_000, Brokers: []source.Broker{{ID: 2}},
		ReplicaSizes: []source.ReplicaSize{{Topic: "t", Partition: 0, Broker: 2, Size: 100_000}}}
	in := ReceiversInput{Job: store.MoveJob{State: store.MoveRunning}, Topo: topo,
		Items: []store.MoveItem{{Topic: "t", Partition: 0, Before: []int32{1}, After: []int32{2}, Bytes: 100_000, State: store.ItemMoving}}}
	for i := range 4 {
		at := base + int64(i)*60_000
		in.Samples = append(in.Samples, store.MoveSample{At: at, Running: true, Receivers: 1})
		in.Rows = append(in.Rows, store.MoveBrokerSample{At: at, Broker: 2, Copied: 40_000 + int64(i)*20_000})
		in.Now = time.UnixMilli(at)
	}
	if r := ReceiversOf(in)[0]; r.State != ETARunning || r.EndMs != 0 {
		t.Errorf("%+v", r)
	}
}
