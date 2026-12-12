package clusters

import (
	"io"
	"net/http"
	"runtime"
	"sort"
	"sync"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/series"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The cost, at 100,000 partitions, of what v16 draws from the series for the list of the topics
// (last write, purge rate, mean size) and of the entry of the silent topic (producer_silent).
// A measure, not a check: it logs the figures (run it with -v, under nice, twice) and fails only
// on a threshold far above them, since the workstation is slow and shared.
//
// The store is filled directly, as the collector would have left it: 3 hours of the fine series
// of the ends of every partition, 24 hours of the series of their starts, 15 days of the totals
// of the topics. The preset is "scale-25000": 25,000 topics of 4 partitions. One topic in 20
// stopped writing (between 4 hours and 5 days ago): those are the silent ones.
const (
	costTopics = 25000
	// The thresholds: 6 to 10 times the figures of the VM under load (notes of the track C).
	costColdLimit = 90 * time.Second
	costWarmLimit = 10 * time.Second
	costHeapLimit = 150 << 20 // bytes
)

// costStopped says that the topic of that number stopped writing; then when, in seconds before now.
func costStopped(i int) (bool, int64) {
	return i%20 == 7, 4*3600 + int64(i*104729)%(5*86400)
}

// seedScale fills the store before the date `at` (seconds, the first reading of the offsets) with
// series that end at the offsets that reading found, so that the readings that follow continue them.
func seedScale(t *testing.T, r *rig, topo *source.Topology, off *source.OffsetsSample, at int64) {
	t.Helper()
	type unit struct {
		key  string
		last int64 // the end at `at`, or the start
		rate int64 // messages per second
		stop int64 // seconds before `at` when it stopped, 0 for a partition that did not
	}
	var ends, starts []unit
	type total struct {
		key       string
		last, stp int64
		rate      int64
	}
	var totals []total
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		stopped, ago := costStopped(i)
		if !stopped {
			ago = 0
		}
		tt := total{key: tp.Name, stp: ago}
		for _, p := range tp.Partitions {
			k := len(ends)
			rate := int64(1 + (k*7919)%200)
			if stopped {
				rate = int64(1 + (k*7919)%20)
			}
			end, start := off.End[tp.Name][p.ID], off.Start[tp.Name][p.ID]
			key := source.PartitionKey(tp.Name, p.ID)
			ends = append(ends, unit{key, end, rate, ago})
			purge := int64(0)
			if k%10 < 7 { // 7 partitions out of 10 are purged
				purge = int64(1 + (k*104729)%100)
			}
			starts = append(starts, unit{key, start, purge, 0})
			tt.last += end
			tt.rate += rate
		}
		totals = append(totals, tt)
	}

	// back gives the value of a series that rose by rate per second up to `at` (or up to `stop`
	// seconds before, then stood), at second t; never below 0.
	back := func(last, rate, stop, t int64) int64 {
		ago := at - t
		if ago < stop {
			ago = stop
		}
		return max(0, last-rate*(ago-stop))
	}
	build := func(step int32, span int64, from, to int64, n int, get func(i int) (key string, f func(t int64) int64)) []store.SeriesBlock {
		var out []store.SeriesBlock
		vals := make([]int64, int(span)/int(step))
		for i := 0; i < n; i++ {
			key, f := get(i)
			for blk := series.SpanStart(from, span); blk <= to; blk += span {
				for j := range vals {
					t := blk + int64(j)*int64(step)
					vals[j] = series.Missing
					if t >= from && t <= to {
						vals[j] = f(t)
					}
				}
				out = append(out, store.SeriesBlock{Key: key, Start: blk, Step: step, Data: series.Encode(blk, step, vals)})
			}
		}
		return out
	}
	// fill encodes the units on several goroutines and writes the blocks as they come.
	fill := func(kind string, n int, mk func(lo, hi int) []store.SeriesBlock) {
		const workers, chunk = 8, 2000
		jobs := make(chan [2]int)
		out := make(chan []store.SeriesBlock, workers)
		var wg sync.WaitGroup
		for range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for j := range jobs {
					out <- mk(j[0], j[1])
				}
			}()
		}
		go func() {
			for lo := 0; lo < n; lo += chunk {
				jobs <- [2]int{lo, min(n, lo+chunk)}
			}
			close(jobs)
			wg.Wait()
			close(out)
		}()
		for blocks := range out {
			if err := r.c.hist.PutSeries(r.ctx, kind, blocks); err != nil {
				t.Error(err)
				return
			}
		}
	}
	begin := time.Now()
	last := at - int64(collector.StepFine) // the reading at `at` is the next point, and it is the collector's
	fine := int64(r.c.Cfg.Retention.Fine.Seconds())
	fill(collector.KindEnd, len(ends), func(lo, hi int) []store.SeriesBlock {
		return build(collector.StepFine, 3600, at-fine-3600, last, hi-lo, func(i int) (string, func(int64) int64) {
			u := ends[lo+i]
			return u.key, func(t int64) int64 { return back(u.last, u.rate, u.stop, t) }
		})
	})
	t.Logf("seed: the ends of %d partitions, 3 h, %v", len(ends), time.Since(begin).Round(time.Millisecond))
	begin = time.Now()
	fill(collector.KindStart, len(starts), func(lo, hi int) []store.SeriesBlock {
		return build(collector.StepCoarse, 3600, at-86400-3600, at-int64(collector.StepCoarse), hi-lo, func(i int) (string, func(int64) int64) {
			u := starts[lo+i]
			return u.key, func(t int64) int64 { return back(u.last, u.rate, 0, t) }
		})
	})
	t.Logf("seed: the starts of %d partitions, 24 h, %v", len(starts), time.Since(begin).Round(time.Millisecond))
	begin = time.Now()
	agg := int64(r.c.Cfg.Retention.Aggregates.Seconds())
	fill(collector.KindTopicEnd, len(totals), func(lo, hi int) []store.SeriesBlock {
		return build(collector.StepAgg, 86400, at-agg, at-int64(collector.StepAgg), hi-lo, func(i int) (string, func(int64) int64) {
			u := totals[lo+i]
			return u.key, func(t int64) int64 { return back(u.last, u.rate, u.stp, t) }
		})
	})
	t.Logf("seed: the totals of %d topics, 15 d, %v", len(totals), time.Since(begin).Round(time.Millisecond))
}

// heapNow is the live heap after a collection.
func heapNow() uint64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

func mibOf(b int64) float64 { return float64(b) / (1 << 20) }

// resetMemos empties what the series cost to read: the marks of the last write, the purge rates,
// the rates of the topics and the entries of the silent topics.
func resetMemos(c *Cluster) {
	c.writes.mu.Lock()
	c.writes.parts, c.writes.topics = nil, nil
	c.writes.mu.Unlock()
	c.purges.mu.Lock()
	c.purges.rates, c.purges.byTopic = nil, nil
	c.purges.mu.Unlock()
	c.cols.mu.Lock()
	c.cols.writes, c.cols.means = nil, nil
	c.cols.mu.Unlock()
	c.silent.mu.Lock()
	c.silent.rates, c.silent.ratesOK, c.silent.entries, c.silent.entriesOK = nil, false, nil, false
	c.silent.mu.Unlock()
}

func medianOf(d []time.Duration) time.Duration {
	s := append([]time.Duration(nil), d...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	return s[len(s)/2]
}

func TestTopicListCostAt100kPartitions(t *testing.T) {
	if testing.Short() {
		t.Skip("100,000 partitions, 15 days of series")
	}
	begin := time.Now()
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: scale-25000\n")
	cfg, err := config.Parse([]byte("alerts:\n  producer_silent: {}\nclusters:\n  - id: demo\n    name: Demo\n    sim: scale-25000\n"))
	if err != nil {
		t.Fatal(err)
	}
	r.reg.SetProducerSilent(cfg.Alerts.ProducerSilent)
	ctx := r.ctx
	c := r.c
	c.coll.CollectTopology(ctx)
	c.coll.CollectOffsets(ctx)
	snap := c.coll.Latest()
	topo, off := snap.Topology, snap.Offsets
	if topo == nil || off == nil {
		t.Fatal("no reading")
	}
	parts := 0
	for _, tp := range topo.Topics {
		parts += len(tp.Partitions)
	}
	t.Logf("the preset: %d topics, %d partitions, first reading in %v", len(topo.Topics), parts, time.Since(begin).Round(time.Millisecond))
	if parts < 100000 {
		t.Fatalf("%d partitions", parts)
	}
	seedScale(t, r, topo, off, off.At/1000)
	r.clk.Advance(15 * time.Second)
	c.coll.CollectOffsets(ctx)

	// reading is what one reading of the offsets costs the memos: the clock moves, the sim answers.
	reading := func(step time.Duration) {
		r.clk.Advance(step)
		c.coll.CollectOffsets(ctx)
	}
	get := func() (time.Duration, int) {
		start := time.Now()
		resp, err := http.Get(r.http.URL + "/api/v1/clusters/demo/topics")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 {
			t.Fatalf("topics: %d %.200s", resp.StatusCode, b)
		}
		return time.Since(start), len(b)
	}
	view := func() *view {
		s := c.coll.Latest()
		return &view{Live: true, At: s.Topology.At, Topology: s.Topology, Snapshot: s}
	}
	took := func(f func()) time.Duration {
		start := time.Now()
		f()
		return time.Since(start)
	}

	// The parts of the list, cold, one by one.
	cur := c.coll.Latest()
	to := cur.Offsets.At / 1000
	t.Logf("cold, last writes (marks of the partitions and of the totals): %v", took(func() {
		if _, err := c.topicWrites(ctx, cur.Topology, cur.Offsets); err != nil {
			t.Error(err)
		}
	}).Round(time.Millisecond))
	t.Logf("cold, purge rates (starts over 24 h): %v", took(func() {
		if _, err := c.purgeRates(ctx, cur.Topology, to); err != nil {
			t.Error(err)
		}
	}).Round(time.Millisecond))
	t.Logf("cold, rates of the topics (totals over 7 d): %v", took(func() {
		if _, err := c.topicRates(ctx, to); err != nil {
			t.Error(err)
		}
	}).Round(time.Millisecond))
	t.Logf("mean sizes (from the topology): %v", took(func() { meanSizes(cur.Topology, cur.Offsets) }).Round(time.Millisecond))
	resetMemos(c)

	// The heap that the memos hold: the live heap with them, then without, one at a time.
	h0 := heapNow()

	// The list: the first call, then the same reading, then a new reading each time.
	cold, size := get()
	t.Logf("GET /topics, cold: %v (%d bytes, 200 topics of %d)", cold.Round(time.Millisecond), size, len(topo.Topics))
	var warm, fresh []time.Duration
	for range 5 {
		d, _ := get()
		warm = append(warm, d)
	}
	h1 := heapNow()
	for range 5 {
		reading(15 * time.Second)
		d, _ := get()
		fresh = append(fresh, d)
	}
	// The alert cycle reads the problems at each reading of the offsets (the silent topics
	// among them) before a user comes: the list then finds the marks and the dates made.
	var alerted []time.Duration
	for range 5 {
		reading(15 * time.Second)
		c.silentTopics(ctx, view())
		d, _ := get()
		alerted = append(alerted, d)
	}
	t.Logf("GET /topics, new reading, silent entry made first (the alert cycle) x5: %v, median %v", alerted, medianOf(alerted))
	reading(6 * time.Minute) // the 5 minutes that the memos of the series used to keep
	past, _ := get()
	reading(31 * time.Minute) // past the 30 minutes that they keep now
	late, _ := get()
	t.Logf("GET /topics, same reading x5: %v, median %v", warm, medianOf(warm))
	t.Logf("GET /topics, new reading each time x5: %v, median %v", fresh, medianOf(fresh))
	t.Logf("GET /topics, 6 minutes on (the memos hold): %v", past.Round(time.Millisecond))
	t.Logf("GET /topics, 37 minutes on (the memos of the series are read again, together): %v", late.Round(time.Millisecond))

	c.writes.mu.Lock()
	marks := len(c.writes.parts) + len(c.writes.topics)
	c.writes.mu.Unlock()
	h2 := heapNow()
	c.writes.mu.Lock()
	c.writes.parts, c.writes.topics = nil, nil
	c.writes.mu.Unlock()
	h3 := heapNow()
	c.purges.mu.Lock()
	c.purges.rates = nil
	c.purges.mu.Unlock()
	h4 := heapNow()
	c.purges.mu.Lock()
	c.purges.byTopic = nil
	c.purges.mu.Unlock()
	c.cols.mu.Lock()
	c.cols.writes, c.cols.means = nil, nil
	c.cols.mu.Unlock()
	c.silent.mu.Lock()
	c.silent.rates, c.silent.entries = nil, nil
	c.silent.mu.Unlock()
	h5 := heapNow()
	t.Logf("heap (MiB): before the first call %.1f; after it %.1f; the memos of v16 hold %.1f in all", mibOf(int64(h0)), mibOf(int64(h1)), mibOf(int64(h2)-int64(h0)))
	t.Logf("heap of each memo (MiB): marks of the last write %.1f (%d marks), purge rates by partition %.1f, results by topic and rates of the silent %.1f",
		mibOf(int64(h2)-int64(h3)), marks, mibOf(int64(h3)-int64(h4)), mibOf(int64(h4)-int64(h5)))

	// The entry of the silent topic, alone: cold, then with its memos.
	resetMemos(c)
	v := view()
	var entries int
	cold2 := took(func() { e, _ := c.silentTopics(ctx, v); entries = len(e) })
	t.Logf("silent entry, cold (rates over 7 d + marks): %v, %d topics", cold2.Round(time.Millisecond), entries)
	reading(15 * time.Second)
	v = view()
	newReading := took(func() { c.silentTopics(ctx, v) })
	t.Logf("silent entry, new reading (rates and marks in memo, marks extended): %v", newReading.Round(time.Millisecond))
	same := took(func() { c.silentTopics(ctx, v) })
	t.Logf("silent entry, same reading (entries in memo): %v", same.Round(time.Microsecond))
	reading(6 * time.Minute)
	v = view()
	t.Logf("silent entry, 6 minutes on (rates over 7 d in memo): %v", took(func() { c.silentTopics(ctx, v) }).Round(time.Millisecond))
	reading(31 * time.Minute)
	v = view()
	t.Logf("silent entry, 37 minutes on (rates over 7 d read again): %v", took(func() { c.silentTopics(ctx, v) }).Round(time.Millisecond))

	if entries == 0 {
		t.Errorf("no silent topic found: the seed does not make any")
	}
	if cold > costColdLimit || cold2 > costColdLimit || late > costColdLimit {
		t.Errorf("cold: list %v, silent entry %v, list 37 minutes on %v, over %v", cold, cold2, late, costColdLimit)
	}
	if m := medianOf(warm); m > costWarmLimit {
		t.Errorf("list, same reading: %v over %v", m, costWarmLimit)
	}
	if m := medianOf(fresh); m > costWarmLimit {
		t.Errorf("list, new reading: %v over %v", m, costWarmLimit)
	}
	if d := int64(h2) - int64(h0); d > costHeapLimit {
		t.Errorf("the memos hold %.1f MiB over %d", mibOf(d), costHeapLimit>>20)
	}
}
