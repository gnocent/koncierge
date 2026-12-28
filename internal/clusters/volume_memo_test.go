package clusters

import (
	"testing"

	"koncierge/internal/source"
)

// withEnds is a reading of the offsets whose ends have all moved on by more, at the date at (ms).
func withEnds(off *source.OffsetsSample, more, at int64) *source.OffsetsSample {
	o := *off
	o.At = at
	o.End = map[string]map[int32]int64{}
	for topic, parts := range off.End {
		o.End[topic] = map[int32]int64{}
		for p, end := range parts {
			o.End[topic][p] = end + more
		}
	}
	return &o
}

func totalIn(vs []brokerVolume) float64 {
	var sum float64
	for _, v := range vs {
		if v.BytesIn != nil {
			sum += *v.BytesIn
		}
	}
	return sum
}

// The volume of the brokers adds up every partition of the cluster: the screen polls the route every 10 s, so it is
// made once for as long as the rates of the partitions it stands on are kept (rateKept), and again with them, or when
// the topology is another one.
func TestTheVolumeOfTheBrokersIsMadeOnceWhileTheRatesAreKept(t *testing.T) {
	r := newRig(t)
	r.run(13)
	snap := r.c.coll.Latest()
	topo, off := snap.Topology, snap.Offsets
	first := r.c.brokerVolumes(r.ctx, topo, off, &snap)
	if totalIn(first) <= 0 {
		t.Fatalf("no volume to compare: %+v", first)
	}
	// The same reading asked again: the volume made is served again (it stands on the present rates, so it is made once per reading).
	if got := totalIn(r.c.brokerVolumes(r.ctx, topo, off, &snap)); got != totalIn(first) {
		t.Errorf("the same reading, the volume is made again: %v, was %v", got, totalIn(first))
	}
	// The rates are read again past rateKept, and the volume with them.
	past := withEnds(off, 5_000_000, off.At+(rateKept+1)*1000)
	if got := totalIn(r.c.brokerVolumes(r.ctx, topo, past, &snap)); got == totalIn(first) {
		t.Errorf("past %d s the volume is still the first one: %v", rateKept, got)
	}
	// A topology that is another one (a leader that moved, a broker that came) is not served from the memo.
	r.run(2)
	other := r.c.coll.Latest()
	if other.Topology == topo {
		t.Skip("the collection did not read the topology again")
	}
	again := withEnds(other.Offsets, 9_000_000, past.At)
	if got := totalIn(r.c.brokerVolumes(r.ctx, other.Topology, again, &other)); got == totalIn(first) {
		t.Errorf("another topology, the same volume: %v", got)
	}
}

// The rates of the partitions, which the volume of the brokers stands on, are read with the other memos once the first
// reading is there: the first call of the screen does not wait for a day of series.
func TestTheRatesOfThePartitionsAreWarmed(t *testing.T) {
	r := newRig(t)
	r.run(13)
	snap := r.c.coll.Latest()
	if r.c.rates.rates != nil {
		t.Fatal("the rates were read before the warming")
	}
	r.c.warm(r.ctx, &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap})
	if r.c.rates.rates == nil {
		t.Error("the warming left the rates of the partitions unread")
	}
}

// A broker with no agent says what the screens say of its partitions now: the sum of the brokers is the produce of the
// cluster, not the sum of 24-hour peaks (a third too high).
func TestTheBrokersWithoutAnAgentAddUpToTheProduceOfTheCluster(t *testing.T) {
	r := newRig(t)
	r.run(13)
	snap := r.c.coll.Latest()
	var sum float64
	for _, v := range r.c.brokerVolumes(r.ctx, snap.Topology, snap.Offsets, &snap) {
		if v.Source != volumeNone {
			t.Skip("the rig has an agent")
		}
		if v.MsgsIn == nil {
			t.Fatalf("broker %d: no rate", v.ID)
		}
		sum += *v.MsgsIn
	}
	var want float64
	rate, _ := snap.SpeedsOfMany()
	for i := range snap.Topology.Topics {
		tp := &snap.Topology.Topics[i]
		for _, p := range tp.Partitions {
			if x, ok := rate(tp.Name, p.ID); ok {
				want += x
			}
		}
	}
	if want <= 0 || sum < want*0.99 || sum > want*1.01 {
		t.Errorf("the brokers add up to %v msg/s, the partitions to %v", sum, want)
	}
}
