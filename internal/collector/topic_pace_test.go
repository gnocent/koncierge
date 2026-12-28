package collector

import (
	"testing"

	"koncierge/internal/series"
	"koncierge/internal/source"
)

// feedParts feeds the collector n readings 15 s apart of a topic whose partitions each receive 100 messages in between: 6.67 a second.
// come says what arrives at a reading: a partition and what it holds then. leaders is the partitions that the topology lists.
func feedParts(t *testing.T, r *rig, topic string, ends map[int32]int64, n int, leaders func(i int) int, come map[int]map[int32]int64, check func(i int, pc pace, sum int64)) int64 {
	t.Helper()
	base := r.clk.Now().UnixMilli() - int64(n)*15_000
	base -= base % (int64(StepAgg) * 1000)
	for i := range n {
		for p := range ends {
			ends[p] += 100
		}
		for p, v := range come[i] {
			ends[p] = v
		}
		sum, cp := int64(0), map[int32]int64{}
		for p, v := range ends {
			cp[p], sum = v, sum+v
		}
		r.coll.bufMu.Lock()
		r.coll.routes[topic] = &route{leader: make([]int32, leaders(i)), followers: make([][]int32, leaders(i)), perMsg: make([]float64, leaders(i))}
		r.coll.bufMu.Unlock()
		r.coll.feed(&source.OffsetsSample{At: base + int64(i)*15_000, End: map[string]map[int32]int64{topic: cp}}, false)
		r.coll.bufMu.RLock()
		pc := counterPace(r.coll.topics[topic].ends, 0)
		end, _ := r.coll.topicEnd(topic)
		r.coll.bufMu.RUnlock()
		if end != sum {
			t.Fatalf("reading %d: end %d, want %d", i, end, sum)
		}
		check(i, pc, sum)
	}
	return base / 1000
}

// keptEnds is what the series of the ends of a topic holds since a date, in seconds.
func keptEnds(r *rig, topic string, from int64) (pts []series.Point) {
	r.coll.bufMu.RLock()
	defer r.coll.bufMu.RUnlock()
	r.coll.aggTopicEnd.EachSince(topic, from, func(at, v int64) { pts = append(pts, series.Point{T: at, V: v}) })
	return pts
}

// A partition that was without leader when the topic was first read and comes back with an end of millions is not traffic: the rate of
// the topic stays that of its partitions, its end is the sum of theirs, and the series kept has a hole where it came: no speed is read
// over it, then the ends again, which a restart of Koncierge goes on from.
func TestTheRateOfATopicIgnoresAPartitionThatWasNeverRead(t *testing.T) {
	r := newRig(t)
	r.run(1)
	const topic = "zz"
	var last int64
	from := feedParts(t, r, topic, map[int32]int64{0: 1000, 1: 5000}, 100, func(int) int { return 3 }, map[int]map[int32]int64{24: {2: 200_000_000}}, func(i int, pc pace, sum int64) {
		if last = sum; i >= 1 && (!pc.known || pc.rate < 200.0/15-0.01 || pc.rate > 300.0/15+0.01) {
			t.Fatalf("reading %d: rate %v (known %v), want between 13.3 and 20", i, pc.rate, pc.known)
		}
	})
	pts := keptEnds(r, topic, from)
	if len(pts) != 3 || pts[1].V > 20_000 || pts[2].T-pts[1].T <= 2*int64(StepAgg) || pts[2].V != last {
		t.Errorf("the series kept: %+v, want the ends, a hole of more than two slices where the partition came, and the ends (%d)", pts, last)
	}
	if measuredPoints(pts) || !measuredPoints(pts[:2]) {
		t.Error("a speed is read over the hole")
	}
}

// What a partition added to the topic holds when it is first read was written since it was added: it counts.
func TestTheRateOfATopicCountsAPartitionThatWasAdded(t *testing.T) {
	r := newRig(t)
	r.run(1)
	const topic = "zz"
	leaders := func(i int) int { return 2 + min(i/24, 1) }
	from := feedParts(t, r, topic, map[int32]int64{0: 1000, 1: 5000}, 60, leaders, map[int]map[int32]int64{24: {2: 60}}, func(i int, pc pace, _ int64) {
		if i >= 1 && (!pc.known || pc.rate < 200.0/15-0.01 || pc.rate > 300.0/15+0.01) {
			t.Fatalf("reading %d: rate %v (known %v)", i, pc.rate, pc.known)
		}
	})
	if pts := keptEnds(r, topic, from); len(pts) != 3 {
		t.Errorf("the series kept has a hole: %+v", pts)
	}
}
