package clusters

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/placement"
	"koncierge/internal/series"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// series of ends a minute apart, at the rates given, one a minute.
func ends(rates ...float64) *peak {
	p := &peak{}
	v := 1000.0
	p.add(0, int64(v))
	for i, r := range rates {
		v += r * 60
		p.add(int64(i+1)*60, int64(math.Round(v)))
	}
	return p
}

func repeat(rate float64, n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = rate
	}
	return out
}

func TestThePeakOfASeries(t *testing.T) {
	if got := ends(repeat(10, 1440)...).value(); got != 10 {
		t.Errorf("10 msg/s all day: %v", got)
	}
	// A spike of half an hour is under 5 % of the day: the percentile ignores
	// it; one of two hours is not.
	short := append(repeat(10, 1410), repeat(100, 30)...)
	long := append(repeat(10, 1320), repeat(100, 120)...)
	if got := ends(short...).value(); got != 10 {
		t.Errorf("half an hour at 100: %v", got)
	}
	if got := ends(long...).value(); got != 100 {
		t.Errorf("two hours at 100: %v", got)
	}
	// Twenty rates: the 95th percentile is the second highest.
	twenty := repeat(1, 18)
	twenty = append(twenty, 50, 80)
	if got := ends(twenty...).value(); got != 50 {
		t.Errorf("twenty rates: %v", got)
	}
	if got := (&peak{}).value(); got != 0 {
		t.Errorf("no point: %v", got)
	}
	one := &peak{}
	one.add(60, 500)
	if one.value() != 0 {
		t.Error("one point gives no rate")
	}
	// A counter that goes back gives no rate, and a point seen again is skipped.
	p := &peak{}
	for _, pt := range [][2]int64{{0, 0}, {60, 600}, {60, 600}, {30, 100}, {120, 550}, {180, 650}} {
		p.add(pt[0], pt[1])
	}
	if p.n != 2 || p.value() != 10 {
		t.Errorf("%d rates, %v", p.n, p.value())
	}
}

// A topic deleted and created again under its name starts its log over: the
// rates of the old one are forgotten, or the new one would look as busy for a
// day. A small step back, a log cut short, forgets nothing.
func TestARecreatedTopicForgetsTheOldRates(t *testing.T) {
	p := ends(repeat(1000, 23*60)...)
	at, v := p.t+60, int64(0)
	for range 60 {
		p.add(at, v)
		at, v = at+60, v+60
	}
	if got := p.value(); got != 1 {
		t.Errorf("an hour at 1 msg/s after 23 at 1,000: %v", got)
	}
	cut := ends(repeat(1000, 100)...)
	cut.add(cut.t+60, cut.v-500)
	if cut.n != 100 || cut.value() != 1000 {
		t.Errorf("a log cut short: %d rates, %v", cut.n, cut.value())
	}
}

// A start not read, its request failed, leaves the partition without a rate:
// counting every message since the first as held would make it look a hundred
// times quieter. The partitions whose start was read keep theirs.
func TestAStartNotReadGivesNoRate(t *testing.T) {
	topo := &source.Topology{Topics: []source.Topic{{Name: "orders", Partitions: []source.Partition{{ID: 0}, {ID: 1}}}}}
	rates := map[string]float64{source.PartitionKey("orders", 0): 10, source.PartitionKey("orders", 1): 10}
	end := map[string]map[int32]int64{"orders": {0: 1_000_000, 1: 1_000_000}}
	for _, c := range []struct {
		start map[string]map[int32]int64
		want  [2]int64
	}{
		{nil, [2]int64{0, 0}},
		{map[string]map[int32]int64{"orders": {1: 990_000}}, [2]int64{0, 5120}},
	} {
		pc := placement.Cluster{Partitions: []placement.Partition{{Topic: "orders", ID: 0, Size: 10_000 * 512}, {Topic: "orders", ID: 1, Size: 10_000 * 512}}}
		estimate(topo, &source.OffsetsSample{End: end, Start: c.start}, rates, &pc)
		if got := [2]int64{pc.Partitions[0].Produced, pc.Partitions[1].Produced}; got != c.want {
			t.Errorf("start %v: %v B/s, want %v", c.start, got, c.want)
		}
	}
}

// A partition of known rate and size gives what it should, and what is read
// counts the groups with members that commit on it; a compacted topic is said.
func TestTheThroughputEstimate(t *testing.T) {
	topo := &source.Topology{
		Topics: []source.Topic{
			{Name: "orders", Partitions: []source.Partition{{ID: 0}, {ID: 1}, {ID: 2}}},
			{Name: "state", Config: map[string]string{"cleanup.policy": "compact"}, Partitions: []source.Partition{{ID: 0}}},
		},
		Groups: []source.Group{{Name: "billing", Members: []source.Member{{ID: "a"}}}, {Name: "audit", Members: []source.Member{{ID: "b"}}}, {Name: "stopped"}},
	}
	off := &source.OffsetsSample{
		End:   map[string]map[int32]int64{"orders": {0: 11_000, 1: 5_000, 2: 7_000}, "state": {0: 3_000}},
		Start: map[string]map[int32]int64{"orders": {0: 1_000, 1: 5_000, 2: 0}, "state": {0: 2_000}},
		Commits: map[string]map[string]map[int32]int64{
			"billing": {"orders": {0: 10_900, 2: 6_000}},
			"audit":   {"orders": {0: 10_000}},
			"stopped": {"orders": {0: 1_000, 2: 1_000}},
		},
	}
	rates := map[string]float64{
		source.PartitionKey("orders", 0): ends(repeat(10, 100)...).value(),
		source.PartitionKey("orders", 1): ends(repeat(10, 100)...).value(),
		source.PartitionKey("state", 0):  ends(repeat(2, 100)...).value(),
	}
	pc := placement.Cluster{Partitions: []placement.Partition{
		{Topic: "orders", ID: 0, Size: 5_120_000}, // 10,000 messages of 512 bytes
		{Topic: "orders", ID: 1, Size: 1_000},     // an empty log: no mean size
		{Topic: "orders", ID: 2, Size: 700_000},   // no series: no rate
		{Topic: "state", ID: 0, Size: 100_000},
	}}
	if compacted := estimate(topo, off, rates, &pc); compacted != 1 {
		t.Errorf("compacted topics: %d", compacted)
	}
	want := [][2]int64{{5120, 2 * 5120}, {0, 0}, {0, 0}, {200, 0}}
	for i, p := range pc.Partitions {
		if [2]int64{p.Produced, p.Read} != want[i] {
			t.Errorf("%s/%d: produced %d, read %d, want %v", p.Topic, p.ID, p.Produced, p.Read, want[i])
		}
	}
}

// From the series the collector keeps: clickstream produces 60 msg/s of 512
// bytes over 12 partitions, about 2.5 KiB/s each, read by one group.
func TestTheThroughputOfASimulatedCluster(t *testing.T) {
	r := newRig(t)
	topo := r.topology()
	pc, err := r.c.placementOf(r.ctx, topo)
	if err != nil {
		t.Fatal(err)
	}
	if _, known, err := r.c.throughput(r.ctx, topo, &pc); err != nil || known {
		t.Fatalf("before any reading: known %v, %v", known, err)
	}
	r.run(4 * 40)
	topo = r.topology()
	if pc, err = r.c.placementOf(r.ctx, topo); err != nil {
		t.Fatal(err)
	}
	compacted, known, err := r.c.throughput(r.ctx, topo, &pc)
	if err != nil || !known {
		t.Fatalf("known %v, %v", known, err)
	}
	if compacted != 0 {
		t.Errorf("small has no compacted topic with a rate: %d", compacted)
	}
	for _, p := range pc.Partitions {
		switch {
		case p.Topic == "clickstream" && (p.Produced < 1500 || p.Produced > 3800 || p.Read != p.Produced):
			t.Errorf("%s/%d: produced %d B/s, read %d", p.Topic, p.ID, p.Produced, p.Read)
		case p.Topic != "clickstream" && p.Produced != 0:
			t.Errorf("%s/%d produces nothing, not %d", p.Topic, p.ID, p.Produced)
		}
	}
}

// The estimate on the large preset with a whole day of the minute series of
// its 100,000 partitions in the store: what it costs, and a rebalance on the
// produced rate through the API.
func TestTheThroughputAtScale(t *testing.T) {
	if testing.Short() {
		t.Skip("fills a day of 100,000 partitions")
	}
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: large\n    actions: {enabled: true}\n")
	r.run(2)
	topo := r.topology()
	now := r.clk.Now().Unix()
	// A day of ends a minute apart, written as the collector writes its blocks. A tenth of the partitions first, then the rest: what
	// the estimate costs is judged by how it grows with the partitions, not by a clock that a loaded machine stretches.
	begin := time.Now()
	var blocks []store.SeriesBlock
	flush := func() {
		if err := r.c.hist.PutSeries(r.ctx, collector.KindEnd, blocks); err != nil {
			t.Fatal(err)
		}
		blocks = blocks[:0]
	}
	vals := make([]int64, 60)
	total := 0
	for _, tp := range topo.Topics {
		total += len(tp.Partitions)
	}
	keys := 0
	fill := func(upTo int) {
		seen := 0
		for _, tp := range topo.Topics {
			for _, p := range tp.Partitions {
				seen++
				if seen <= keys || seen > upTo {
					continue
				}
				key := source.PartitionKey(tp.Name, p.ID)
				rate := int64(1 + (seen*7919)%500)
				for hour := series.HourStart(now - 24*3600); hour < series.HourStart(now); hour += 3600 {
					for i := range vals {
						vals[i] = (hour - now + 24*3600 + int64(i)*60) * rate
					}
					blocks = append(blocks, store.SeriesBlock{Key: key, Start: hour, Step: collector.StepCoarse, Data: series.Encode(hour, collector.StepCoarse, vals)})
				}
				if len(blocks) >= 200_000 {
					flush()
				}
			}
		}
		flush()
		keys = upTo
	}
	pc, err := r.c.placementOf(r.ctx, topo)
	if err != nil {
		t.Fatal(err)
	}
	// estimate reads the rates from the history, forgetting those it holds, and takes the shortest of three runs.
	estimate := func() time.Duration {
		best := time.Duration(1<<63 - 1)
		for i := 0; i < 3; i++ {
			r.c.rates.mu.Lock()
			r.c.rates.rates = nil
			r.c.rates.mu.Unlock()
			begin := time.Now()
			_, known, err := r.c.throughput(r.ctx, topo, &pc)
			took := time.Since(begin)
			if err != nil || !known {
				t.Fatalf("known %v, %v", known, err)
			}
			best = min(best, took)
		}
		return best
	}
	fill(total / 10)
	tenth := estimate()
	fill(total)
	t.Logf("%d partitions filled in %v", keys, time.Since(begin).Round(time.Millisecond))
	took := estimate()
	rated := 0
	for _, p := range pc.Partitions {
		if p.Produced > 0 {
			rated++
		}
	}
	t.Logf("estimate: %v (a tenth of the partitions: %v), %d partitions with a rate", took.Round(time.Millisecond), tenth.Round(time.Millisecond), rated)
	if factor := slowFactor(t); took > throughputBudget(factor) {
		t.Logf("estimate: %v, OVER %v (KONCIERGE_TEST_SLOW factor %v)", took, throughputBudget(factor), factor)
	}
	// Ten times the partitions must not cost much more than ten times the time: a quadratic cost would make it a hundred.
	if ratio := float64(took) / float64(max(tenth, time.Millisecond)); ratio > 40 {
		t.Errorf("the estimate grew %.1f times for ten times the partitions (a tenth: %v, all: %v)", ratio, tenth, took)
	}

	// The rates are kept a while: the plans that follow do not read them again.
	body := actionBody{Kind: actRebalance, Criteria: []placement.Criterion{{Name: placement.ByProduced, Tolerance: 0.1}, {Name: placement.ByDisk, Tolerance: 0.1}, {Name: placement.ByReplicas, Tolerance: 0.1}}}
	r.c.rates.mu.Lock()
	held := reflect.ValueOf(r.c.rates.rates).Pointer()
	r.c.rates.mu.Unlock()
	begin = time.Now()
	p := r.plan(body)
	took = time.Since(begin)
	r.c.rates.mu.Lock()
	reread := reflect.ValueOf(r.c.rates.rates).Pointer() != held
	r.c.rates.mu.Unlock()
	if reread {
		t.Error("the plan read the rates again: it must use the ones the estimate kept")
	}
	v := p.view(t)
	var spreads []string
	for _, s := range v.Criteria {
		spreads = append(spreads, fmt.Sprintf("%s %.1f → %.1f %%", s.Name, s.Before, s.After))
	}
	t.Logf("rebalance on the produced rate: %v, %d partitions, %s", took.Round(time.Millisecond), v.Partitions, strings.Join(spreads, ", "))
	if took > 3*time.Second {
		t.Logf("plan: %v, OVER 3s", took)
	}
	r.c.rates.mu.Lock()
	r.c.rates.rates = nil
	r.c.rates.mu.Unlock()
	begin = time.Now()
	r.plan(body)
	t.Logf("the same plan, the rates read again: %v", time.Since(begin).Round(time.Millisecond))
}

// The mean write rate of a partition is the rise of its end over the time the points cover: a pause counts in it,
// a small step back is not taken off, a log that started over forgets what came before, and one point gives none.
func TestTheMeanWriteRateOfASeries(t *testing.T) {
	// 10 msg/s for an hour, nothing for an hour: 5 msg/s on average, where the 95th percentile says 10.
	p := ends(append(repeat(10, 60), repeat(0, 60)...)...)
	if m, ok := p.mean(); !ok || math.Abs(m-5) > 0.01 {
		t.Errorf("mean %v %v", m, ok)
	}
	if p.value() != 10 {
		t.Errorf("percentile %v", p.value())
	}
	cut := ends(repeat(1000, 100)...)
	cut.add(cut.t+60, cut.v-500) // a log cut short
	cut.add(cut.t+60, cut.v+60*1000)
	if m, ok := cut.mean(); !ok || m < 990 || m > 1010 {
		t.Errorf("a log cut short keeps its rate: %v", m)
	}
	// A topic deleted and created again: only the new log counts.
	re := ends(repeat(1000, 23*60)...)
	at, v := re.t+60, int64(0)
	for range 60 {
		re.add(at, v)
		at, v = at+60, v+60
	}
	if m, ok := re.mean(); !ok || math.Abs(m-1) > 0.05 {
		t.Errorf("an hour at 1 msg/s after a recreation: %v", m)
	}
	one := &peak{}
	one.add(60, 500)
	if _, ok := one.mean(); ok {
		t.Error("one point gives no mean")
	}
}

// The write rates of a simulated cluster come from the same pass as the percentile; they are kept as long as the purge rates
// (half an hour), where the percentile is kept five minutes: a later call does not read the day again.
func TestWriteRatesOfASimulatedCluster(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	got, err := r.c.writeRates(r.ctx, r.c.coll.Latest().Offsets.At/1000)
	if err != nil {
		t.Fatal(err)
	}
	var rate float64
	for key, v := range got {
		if strings.HasPrefix(key, source.PartitionKey("clickstream", 0)) {
			rate = v
		}
	}
	if rate < 1 || rate > 10 {
		t.Errorf("clickstream writes %v msg/s on a partition, the simulator says about 5", rate)
	}
}

func TestWriteRatesAreKeptAsLongAsThePurgeRates(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	to := r.c.coll.Latest().Offsets.At / 1000
	if _, err := r.c.writeRates(r.ctx, to); err != nil {
		t.Fatal(err)
	}
	// The rig holds forty minutes of series: the means still move, and the five minutes hold (what a replay of the end-to-end suite needs).
	if !r.c.rates.meansMoving {
		t.Error("forty minutes of series do not make a settled mean")
	}
	if _, err := r.c.writeRates(r.ctx, to+rateKept+60); err != nil || r.c.rates.at != to+rateKept+60 {
		t.Errorf("the means still move, the pass is read again after five minutes: at %d (%v)", r.c.rates.at, err)
	}
	// A day of series covered: the means are settled.
	r.c.rates.meansMoving = false
	to = r.c.rates.at
	at := r.c.rates.at
	// Past the five minutes of the percentile, within the half hour: kept, the pass is not made again.
	if _, err := r.c.writeRates(r.ctx, to+rateKept+60); err != nil || r.c.rates.at != at {
		t.Errorf("read again after %d s: at %d, was %d (%v)", rateKept+60, r.c.rates.at, at, err)
	}
	// The means move again (a partition without its mean): the five minutes hold again.
	r.c.rates.meansMoving = true
	if _, err := r.c.writeRates(r.ctx, to+rateKept+60); err != nil || r.c.rates.at != to+rateKept+60 {
		t.Errorf("a partition lacks its mean, the pass is not made again: at %d (%v)", r.c.rates.at, err)
	}
	// Past the half hour: read again.
	last := r.c.rates.at + purgeKept + 60
	if _, err := r.c.writeRates(r.ctx, last); err != nil || r.c.rates.at != last {
		t.Errorf("not read again after %d s: at %d, want %d (%v)", purgeKept+60, r.c.rates.at, last, err)
	}
}
