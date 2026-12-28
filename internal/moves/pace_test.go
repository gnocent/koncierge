package moves

import (
	"slices"
	"testing"
	"time"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// reading is what a minute of a job says of broker 2.
type reading struct {
	copied      int64
	idle, muted bool
	limit       int64 // the throttle at that reading
}

// minutes appends n readings, each one adding speed bytes to what was copied.
func minutes(rs []reading, n int, speed int64, idle, muted bool, limit int64) []reading {
	for range n {
		var was int64
		if len(rs) > 0 {
			was = rs[len(rs)-1].copied
		}
		rs = append(rs, reading{was + speed, idle, muted, limit})
	}
	return rs
}

// brokerTwo is the receiver of a job that moves one partition of share bytes to broker 2, size being what is read of it there.
func brokerTwo(rs []reading, limit, share, size int64, change func(*ReceiversInput)) Receiver {
	in := ReceiversInput{
		Job:   store.MoveJob{State: store.MoveRunning, Rate: limit},
		Items: []store.MoveItem{{Topic: "t", Before: []int32{1}, After: []int32{2}, Bytes: share, State: store.ItemMoving}},
		Topo: &source.Topology{Brokers: []source.Broker{{ID: 1}, {ID: 2}},
			ReplicaSizes: []source.ReplicaSize{{Topic: "t", Broker: 2, Size: size}}},
	}
	for i, r := range rs {
		at := int64(i) * 60_000
		in.Samples = append(in.Samples, store.MoveSample{At: at, Running: true, Receivers: 1, Rate: r.limit})
		in.Rows = append(in.Rows, store.MoveBrokerSample{At: at, Broker: 2, Copied: r.copied, Muted: r.muted, Idle: r.idle})
		in.Now = time.UnixMilli(at + 1000)
	}
	if change != nil {
		change(&in)
	}
	return ReceiversOf(in)[0]
}

const big = int64(1_000_000)

func TestAWaitIsNoSpeedOfTheBroker(t *testing.T) {
	rs := minutes(nil, 6, 6000, false, false, 100)
	rs = minutes(rs, 20, 0, true, false, 100)
	// Sent again, before any reading says so.
	if r := brokerTwo(rs, 100, big, 36_000, nil); r.State != ETARunning || r.Rate != 100 || r.Pace != PaceCapped {
		t.Errorf("just sent after a wait: %+v", r)
	}
	rs = minutes(rs, 1, 0, false, false, 100)
	rs = minutes(rs, 5, 6000, false, false, 100)
	if r := brokerTwo(rs, 100, big, 72_000, nil); r.Rate != 100 {
		t.Errorf("after a wait: %+v", r)
	}
	// Busy and copying nothing is another matter.
	rs = minutes(rs, 16, 0, false, false, 100)
	if r := brokerTwo(rs, 100, big, 72_000, nil); r.State != ETAStalled {
		t.Errorf("stalled: %+v", r)
	}
}

func TestPaceIsJudgedAtTheThrottleInForce(t *testing.T) {
	rs := minutes(nil, 16, 6000, false, false, 100)
	rs = minutes(rs, 1, 6000, false, false, 250)
	if r := brokerTwo(rs, 250, big, 100_000, nil); r.Pace != "" {
		t.Errorf("one reading at the new throttle: %+v", r)
	}
	rs = minutes(rs, 3, 15_000, false, false, 250)
	if r := brokerTwo(rs, 250, big, 100_000, nil); r.Pace != PaceCapped {
		t.Errorf("at the new throttle: %+v", r)
	}
}

func TestAReceiverWithNoDirectoryReadIsSilent(t *testing.T) {
	rs := minutes(nil, 6, 6000, false, false, 100)
	r := brokerTwo(rs, 100, big, 36_000, func(in *ReceiversInput) {
		in.Topo.LogDirs = []source.LogDir{{Broker: 1, Total: 10}, {Broker: 2, Err: "gone"}}
	})
	if r.State != ETAPartial || r.Rate != 0 || r.Pace != "" {
		t.Errorf("receiver: %+v", r)
	}
}

// The return of a broker that was silent brings in one reading what was copied meanwhile: that is no speed.
func TestTheCatchUpOfASilenceIsNoSpeed(t *testing.T) {
	rs := minutes(nil, 6, 6000, false, false, 100)
	rs = minutes(rs, 20, 0, false, true, 100)
	rs = minutes(rs, 1, 126_000, false, false, 100)
	rs = minutes(rs, 3, 6000, false, false, 100)
	if r := brokerTwo(rs, 100, big, 180_000, nil); r.Rate != 100 {
		t.Errorf("receiver: %+v", r)
	}
}

func TestEndedIsNotSaidBeforeTheLastPartition(t *testing.T) {
	rs := minutes(nil, 3, 0, false, false, 100)
	rs = minutes(rs, 2, 0, true, false, 100)
	// Empty partitions: the bytes are all there from the first row.
	r := brokerTwo(rs, 100, 0, 0, func(in *ReceiversInput) { in.Items[0].State = store.ItemDone })
	if r.EndedMs != 3*60_000 {
		t.Errorf("ended: %+v", r)
	}
}

func TestAtTheBoundNeitherPaceNorStall(t *testing.T) {
	rs := minutes(nil, 6, 6000, false, false, 100)
	rs = minutes(rs, 16, 0, false, false, 100)
	// The partition grew past its planned size and is still on its way.
	if r := brokerTwo(rs, 100, 36_000, 40_000, nil); r.State != ETAMeasuring || r.Pace != "" {
		t.Errorf("receiver: %+v", r)
	}
}

func TestTheLotsAreNoSlowness(t *testing.T) {
	const mib = int64(1 << 20)
	// Partitions of 1 MiB, 5 at once every 5 s: 1 MiB/s at most under a throttle of 20.
	rs := minutes(nil, 6, 54*mib, false, false, 20*mib)
	if r := brokerTwo(rs, 20*mib, mib, 0, nil); r.State != ETARunning || r.Pace != PaceFree {
		t.Errorf("receiver: %+v", r)
	}
}

func TestNoPaceWithoutSizes(t *testing.T) {
	rs := minutes(nil, 6, 6000, false, false, 100)
	r := brokerTwo(rs, 100, big, 0, func(in *ReceiversInput) { in.Topo.ReplicaSizes = nil })
	if r.State != ETABytesUnknown || r.Pace != "" {
		t.Errorf("receiver: %+v", r)
	}
}

// A receiver that answers for no directory is said silent on its rows, as one set aside is.
func TestSampleSaysTheUnreadReceiverSilent(t *testing.T) {
	k := newRig(t, busy)
	id := k.start(k.items("t"))
	k.clk.Advance(Every)
	k.seen(k.clk.Now())
	k.step()
	moving, err := k.st.MoveItems(k.ctx, id, store.ItemMoving, 100, 0)
	if err != nil || len(Receivers(moving)) < 2 {
		t.Fatalf("in progress: %v %v", moving, err)
	}
	quiet := Receivers(moving)[0]
	k.clk.Advance(Every)
	k.seen(k.clk.Now())
	k.topo.LogDirs = slices.DeleteFunc(slices.Clone(k.topo.LogDirs), func(d source.LogDir) bool { return d.Broker == quiet })
	k.topo.LogDirs = append(k.topo.LogDirs, source.LogDir{Broker: quiet, Err: "gone"})
	k.step()
	for broker, b := range k.last(id) {
		if b.Muted != (broker == quiet) {
			t.Errorf("broker %d: %+v", broker, b)
		}
	}
}

// A job whose partitions in progress have reached their planned size is not said stalled.
func TestJobAtTheBoundIsNotStalled(t *testing.T) {
	k := newRig(t, busy)
	id, err := k.r.Start(k.ctx, store.MoveJob{Kind: "placement.move", Target: "t", Actor: "alice", Rate: 1}, k.items("t"), k.topo)
	if err != nil {
		t.Fatal(err)
	}
	k.clk.Advance(Every)
	k.seen(k.clk.Now())
	k.step()
	moving, err := k.st.MoveItems(k.ctx, id, store.ItemMoving, 100, 0)
	if err != nil || len(moving) == 0 {
		t.Fatalf("in progress: %v %v", moving, err)
	}
	var sizes []source.ReplicaSize
	for _, it := range moving {
		for _, b := range arriving(it) {
			sizes = append(sizes, source.ReplicaSize{Topic: it.Topic, Partition: it.Partition, Broker: b, Size: it.Bytes})
		}
	}
	for range 20 {
		k.clk.Advance(time.Minute)
		k.seen(k.clk.Now())
		k.topo.ReplicaSizes = sizes
		k.step()
	}
	p, _, _, err := k.r.Progress(k.ctx, k.job(id))
	if err != nil || p.ETA == nil || p.ETA.State == ETAStalled {
		t.Errorf("estimate: %+v %v", p.ETA, err)
	}
}
