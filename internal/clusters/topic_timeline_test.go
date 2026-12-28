package clusters

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/series"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// timelineOut is the answer of the axis of time of a topic.
type timelineOut struct {
	At       int64  `json:"at"`
	Live     bool   `json:"live"`
	From     int64  `json:"from"`
	To       int64  `json:"to"`
	Step     int64  `json:"step"`
	DataFrom int64  `json:"data_from"`
	Group    string `json:"group"`
	Items    []struct {
		Partition int32           `json:"partition"`
		Produced  []int64         `json:"produced"`
		Commit    json.RawMessage `json:"commit"`
	} `json:"items"`
}

// seedEnds writes the coarse end offsets of the partitions of a topic in the store, one a minute
// over [from, to] (seconds): end gives the offset of a partition at a time.
func (r *rig) seedEnds(topic string, parts int, from, to int64, end func(p int32, t int64) int64) {
	r.t.Helper()
	var blocks []store.SeriesBlock
	for p := range int32(parts) {
		for hour := series.HourStart(from); hour <= to; hour += 3600 {
			vals := make([]int64, 60)
			for i := range vals {
				vals[i] = series.Missing
				if t := hour + int64(i)*60; t >= from && t <= to {
					vals[i] = end(p, t)
				}
			}
			blocks = append(blocks, store.SeriesBlock{Key: source.PartitionKey(topic, p), Start: hour, Step: collector.StepCoarse, Data: series.Encode(hour, collector.StepCoarse, vals)})
		}
	}
	if err := r.c.hist.PutSeries(r.ctx, collector.KindEnd, blocks); err != nil {
		r.t.Fatal(err)
	}
}

// replayed is a rig whose only topology capture is at t0, with its offsets read an hour later: a
// date between the two reads the stored series and none of the readings in memory.
func replayed(t *testing.T) (*rig, int64) {
	r := newRig(t)
	r.c.coll.CollectTopology(r.ctx)
	r.clk.Advance(time.Hour)
	r.c.coll.CollectOffsets(r.ctx)
	return r, t0.Add(30 * time.Minute).UnixMilli()
}

func TestTheAxisOfTimeHoldsWhatEachPartitionProducedInEachStep(t *testing.T) {
	r, at := replayed(t)
	to := at / 1000
	// Partition 0 produces 10 msg/s all along; partition 1 produces nothing for the first half of the
	// day, then 20 msg/s, and goes back to another log (a smaller end) three hours before the end;
	// the others are not read.
	r.seedEnds("orders", 2, to-24*3600, to, func(p int32, ts int64) int64 {
		switch {
		case p == 0:
			return 5000 + 10*(ts-(to-24*3600))
		case ts < to-12*3600:
			return 7
		case ts < to-3*3600:
			return 7 + 20*(ts-(to-12*3600))
		default:
			return 100 + 20*(ts-(to-3*3600))
		}
	})
	var out timelineOut
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/topics/orders/timeline?range=6h&at=%d", at), &out); status != 200 {
		t.Fatalf("status %d", status)
	}
	// 6 h in at most 240 steps of whole minutes: 120 s, 180 steps.
	if out.Live || out.At != at || out.To != at || out.Step != 120 || out.From != at-6*3600*1000 || len(out.Items) != 6 {
		t.Fatalf("%+v", out)
	}
	byPartition := map[int32][]int64{}
	for _, it := range out.Items {
		if len(it.Produced) != 180 {
			t.Fatalf("partition %d: %d steps", it.Partition, len(it.Produced))
		}
		if it.Commit != nil {
			t.Errorf("partition %d: a commit without a group", it.Partition)
		}
		byPartition[it.Partition] = it.Produced
	}
	var sum int64
	for i, n := range byPartition[0] {
		if n != 1200 {
			t.Fatalf("partition 0, step %d: %d, expected 1200", i, n)
		}
		sum += n
	}
	if sum != 10*6*3600 {
		t.Errorf("the sum is not kept: %d", sum)
	}
	// Partition 1 produces 20 msg/s in the first three hours (2,400 a step), then goes back to
	// another log: the reading that goes back counts nothing, so its step holds the other minute
	// only (1,200), and no step is negative.
	var half int
	for i, n := range byPartition[1] {
		switch {
		case n < 0:
			t.Fatalf("partition 1, step %d: %d", i, n)
		case n == 1200:
			half++
		case n != 2400:
			t.Errorf("partition 1, step %d: %d", i, n)
		}
	}
	if half != 1 {
		t.Errorf("partition 1: %d steps cut by the other log, expected one", half)
	}
	for _, p := range []int32{2, 5} {
		for _, n := range byPartition[p] {
			if n != noReading {
				t.Fatalf("partition %d is not read: %d", p, n)
			}
		}
	}
	if out.DataFrom != out.From {
		t.Errorf("the data reach the start of the axis: from %d, data from %d", out.From, out.DataFrom)
	}
}

func TestTheAxisOfTimeSaysWhereTheDataBegin(t *testing.T) {
	r, at := replayed(t)
	to := at / 1000
	// A cluster of three hours: a day does not fit in what was kept.
	r.seedEnds("orders", 6, to-3*3600, to, func(p int32, ts int64) int64 { return ts })
	var out timelineOut
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/topics/orders/timeline?range=24h&at=%d", at), &out); status != 200 {
		t.Fatalf("status %d", status)
	}
	// A day in steps of 6 min (240 steps).
	if out.Step != 360 || out.From != at-24*3600*1000 || out.DataFrom != (to-3*3600)*1000 {
		t.Fatalf("step %d, from %d, data from %d, expected %d", out.Step, out.From, out.DataFrom, (to-3*3600)*1000)
	}
	steps := out.Items[0].Produced
	if len(steps) != 240 || steps[len(steps)-1] != 360 {
		t.Fatalf("%d steps, the last %d", len(steps), steps[len(steps)-1])
	}
	for i, n := range steps {
		if (n == noReading) != (i < 240-30) { // the last 30 steps hold the three hours
			t.Fatalf("step %d: %d", i, n)
		}
	}

	// Nothing stored: no date to give.
	var none timelineOut
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/topics/clickstream/timeline?range=1h&at=%d", at), &none); status != 200 || none.DataFrom != 0 {
		t.Errorf("%d, data from %d", status, none.DataFrom)
	}
}

func TestTheAxisOfTimeRefusesWhatItDoesNotKnow(t *testing.T) {
	r := newRig(t)
	r.run(2)
	for path, want := range map[string]int{
		"/api/v1/clusters/demo/topics/orders/timeline?range=1h":   200,
		"/api/v1/clusters/demo/topics/orders/timeline":            200,
		"/api/v1/clusters/demo/topics/orders/timeline?range=72h":  200,
		"/api/v1/clusters/demo/topics/nope/timeline?range=1h":     404,
		"/api/v1/clusters/nope/topics/orders/timeline?range=1h":   404,
		"/api/v1/clusters/demo/topics/orders/timeline?range=2h":   400,
		"/api/v1/clusters/demo/topics/orders/timeline?range=30d":  400,
		"/api/v1/clusters/demo/topics/orders/timeline?range=7d":   200,
		"/api/v1/clusters/demo/topics/orders/timeline?range=15d":  200,
		"/api/v1/clusters/demo/topics/orders/timeline?steps=0":    400,
		"/api/v1/clusters/demo/topics/orders/timeline?steps=241":  400,
		"/api/v1/clusters/demo/topics/orders/timeline?steps=x":    400,
		"/api/v1/clusters/demo/topics/orders/timeline?steps=96":   200,
		"/api/v1/clusters/demo/topics/orders/timeline?range=24":   400,
		"/api/v1/clusters/demo/topics/orders/timeline?range=1h&x": 200,
	} {
		if status := r.get(path, nil); status != want {
			t.Errorf("%s: %d, expected %d", path, status, want)
		}
	}
}

// Live, a group is dated by the marks of the delay: the message at its commit is younger than the
// last end that stood at or before it and older than the first one beyond.
func TestTheAxisOfTimeDatesTheCommitOfAGroup(t *testing.T) {
	r := newRig(t)
	type reading struct {
		at   int64
		ends map[int32]int64
	}
	var readings []reading
	for i := range 60 {
		if i%2 == 0 {
			r.c.coll.CollectTopology(r.ctx)
		}
		r.c.coll.CollectOffsets(r.ctx)
		off := r.c.coll.Latest().Offsets
		readings = append(readings, reading{off.At, off.End["clickstream"]})
		r.clk.Advance(15 * time.Second)
	}
	// A group commits the message that stood 20 readings ago on four partitions: the other two
	// are not committed. It is read at the next cycle.
	old := readings[40]
	commit := map[int32]int64{0: old.ends[0] + 1, 1: old.ends[1] + 1, 2: old.ends[2] + 1, 3: old.ends[3] + 1}
	if err := r.c.src.OffsetsCommit(r.ctx, "probe", map[string]map[int32]int64{"clickstream": commit}); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectTopology(r.ctx) // the group is listed by the topology
	r.c.coll.CollectOffsets(r.ctx)

	var out timelineOut
	if status := r.get("/api/v1/clusters/demo/topics/clickstream/timeline?range=1h&group=probe", &out); status != 200 {
		t.Fatalf("status %d", status)
	}
	if !out.Live || out.Group != "probe" || out.Step != 15 || len(out.Items) != 12 {
		t.Fatalf("%+v", out)
	}
	for _, it := range out.Items {
		if it.Partition > 3 {
			if string(it.Commit) != "null" {
				t.Errorf("partition %d is not committed: %s", it.Partition, it.Commit)
			}
			continue
		}
		var c struct {
			Since *int64 `json:"since"`
			Until int64  `json:"until"`
		}
		if err := json.Unmarshal(it.Commit, &c); err != nil || c.Since == nil {
			t.Fatalf("partition %d: %s", it.Partition, it.Commit)
		}
		// The message came after the reading 40 and before the next one that moved the end.
		next := readings[41]
		if *c.Since < old.at || c.Until > next.at+15000 || *c.Since > c.Until {
			t.Errorf("partition %d: between %d and %d, the message came after %d and before %d", it.Partition, *c.Since, c.Until, old.at, next.at)
		}
	}

	// A group the topic does not know commits nothing: null everywhere, not an error.
	var ghost timelineOut
	if status := r.get("/api/v1/clusters/demo/topics/clickstream/timeline?range=1h&group=ghost", &ghost); status != 200 || ghost.Group != "ghost" {
		t.Fatalf("ghost: %d", status)
	}
	for _, it := range ghost.Items {
		if string(it.Commit) != "null" {
			t.Errorf("partition %d: %s", it.Partition, it.Commit)
		}
	}

	// What the topic produced over the hour is the difference of its ends: the first reading has
	// no step of its own.
	first, last := readings[0], r.c.coll.Latest().Offsets.End["clickstream"]
	for _, it := range out.Items {
		var sum int64
		for _, n := range it.Produced {
			sum += max(n, 0)
		}
		if want := last[it.Partition] - first.ends[it.Partition]; sum != want {
			t.Errorf("partition %d: %d produced, the ends say %d", it.Partition, sum, want)
		}
	}
}

// At a date, the marks are those of the present: no group is dated.
func TestTheAxisOfTimeDoesNotDateAGroupInThePast(t *testing.T) {
	r, at := replayed(t)
	var out timelineOut
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/topics/orders/timeline?range=1h&group=analytics&at=%d", at), &out); status != 200 || out.Group != "" {
		t.Fatalf("%d %+v", status, out)
	}
	for _, it := range out.Items {
		if it.Commit != nil {
			t.Errorf("partition %d: %s", it.Partition, it.Commit)
		}
	}
}

// A topic of 1,200 partitions with a day of coarse readings opens in under three seconds: the
// partitions are read in one pass over the keys of the topic, not one series each. Under -race
// the content is checked but the time is not: the checks of pointers that the detector adds to
// the SQLite driver (pure Go, unsafe) make the read about 17 times slower, 4 s against 0.24 s,
// whatever the code. The time is measured by the run without -race.
func TestTheAxisOfTimeOfATopicOf1200PartitionsOpensInThreeSeconds(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "big", Partitions: 1200, RF: 3, RateMsgsPerSec: 1200}); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectTopology(r.ctx)
	r.clk.Advance(time.Hour)
	r.c.coll.CollectOffsets(r.ctx)
	at := t0.Add(30 * time.Minute).UnixMilli()
	to := at / 1000
	// Another topic is stored beside it: its keys are not read.
	r.seedEnds("orders", 6, to-24*3600, to, func(p int32, ts int64) int64 { return ts })
	start := time.Now()
	r.seedEnds("big", 1200, to-24*3600, to, func(p int32, ts int64) int64 { return (ts - (to - 24*3600)) * int64(1+p%7) })
	t.Logf("filled in %v", time.Since(start).Round(time.Millisecond))

	var out timelineOut
	start = time.Now()
	status := r.get(fmt.Sprintf("/api/v1/clusters/demo/topics/big/timeline?range=24h&at=%d", at), &out)
	took := time.Since(start)
	t.Logf("1,200 partitions, 24 h: %v", took.Round(time.Millisecond))
	if status != 200 || len(out.Items) != 1200 || len(out.Items[1199].Produced) != 240 {
		t.Fatalf("%d: %d items", status, len(out.Items))
	}
	// Partition p produces 1+p%7 messages a second: 360 s a step.
	for _, it := range out.Items {
		if want := 360 * int64(1+it.Partition%7); it.Produced[100] != want {
			t.Fatalf("partition %d: %d a step, expected %d", it.Partition, it.Produced[100], want)
		}
	}
	if slowdown == 1 && took > 3*time.Second {
		t.Errorf("%v, over 3 s", took)
	}
}

// What a partition produced while nothing was read is not one step of production: the reading
// that follows a gap is a new baseline. The steps of the gap stay unread, and the step of the
// return counts only what was produced between readings that are close.
func TestTheAxisOfTimeDoesNotPutTheProductionOfAGapInTheStepOfTheReturn(t *testing.T) {
	r, at := replayed(t)
	to := at / 1000
	gap := to - 3*3600 // a step boundary of the axis: the readings stop for ten minutes after it
	r.seedEnds("orders", 1, to-24*3600, to, func(p int32, ts int64) int64 {
		if ts > gap && ts <= gap+600 {
			return series.Missing
		}
		return 5000 + 10*(ts-(to-24*3600))
	})
	var out timelineOut
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/topics/orders/timeline?range=6h&at=%d", at), &out); status != 200 {
		t.Fatalf("status %d", status)
	}
	if out.Step != 120 || len(out.Items) < 1 {
		t.Fatalf("%+v", out)
	}
	var steps []int64
	for _, it := range out.Items {
		if it.Partition == 0 {
			steps = it.Produced
		}
	}
	first := (gap - out.From/1000) / out.Step // the step after the boundary: (gap, gap+120]
	for i, n := range steps {
		var want int64 = 1200
		switch {
		case int64(i) >= first && int64(i) < first+5: // the ten minutes without a reading
			want = noReading
		case int64(i) == first+5: // the return: its reading is the new baseline, the next one counts a minute
			want = 600
		}
		if n != want {
			t.Errorf("step %d: %d, expected %d", i, n, want)
		}
	}
}

// The axis falls on the columns of a heatmap when it is told how many it holds: every period of the
// screens gives as many steps as columns, each of the length of a column.
func TestTheAxisOfTimeFallsOnTheColumnsAsked(t *testing.T) {
	r, at := replayed(t)
	for _, c := range []struct {
		rng        string
		steps      int
		step, span int64
	}{
		{"1h", 12, 300, 3600},
		{"6h", 72, 300, 6 * 3600},
		{"24h", 96, 900, 24 * 3600},
		{"7d", 84, 7200, 7 * 24 * 3600},
		{"15d", 90, 14400, 15 * 24 * 3600},
	} {
		var out timelineOut
		if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/topics/orders/timeline?range=%s&steps=%d&at=%d", c.rng, c.steps, at), &out); status != 200 {
			t.Fatalf("%s: status %d", c.rng, status)
		}
		if out.Step != c.step || out.To-out.From != c.span*1000 || len(out.Items) == 0 || len(out.Items[0].Produced) != c.steps {
			t.Errorf("%s: step %d, span %d ms, %d steps; expected %d, %d ms, %d", c.rng, out.Step, out.To-out.From, len(out.Items[0].Produced), c.step, c.span*1000, c.steps)
		}
	}
}

// A share group has no commit: the axis names no group and dates nothing for it.
func TestTheAxisOfTimeDoesNotDateAShareGroup(t *testing.T) {
	r := newRig(t)
	r.shareGroup(&shareFake{state: "Stable", members: 1, lags: map[int32]int64{0: 10, 1: 0, 2: 0, 3: 0}})
	var out timelineOut
	if status := r.get("/api/v1/clusters/demo/topics/audit-log/timeline?range=1h&group=share-g", &out); status != 200 || out.Group != "" {
		t.Fatalf("%d, group %q", status, out.Group)
	}
	for _, it := range out.Items {
		if it.Commit != nil {
			t.Errorf("partition %d: %s", it.Partition, it.Commit)
		}
	}
}
