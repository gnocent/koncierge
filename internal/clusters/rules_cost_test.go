package clusters

import (
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/series"
	"koncierge/internal/store"
)

// The cost, at 100,000 partitions, of the relative rules (an alert cycle that judges them, the replay of
// a rule over 15 days, the memory that the cache of a slice holds). A measure, not a check: it logs the
// figures (run it with -v, under nice, twice) and fails only on a threshold far above them, since the
// workstation is slow and shared. The criterion of the plan is read on the figures, not asserted: a cycle
// with a relative rule that costs more than 2 times the cycle without, warm, or a cold cycle over 10 s.
//
// The store is filled directly, as the collector would have left it: 16 days of the series of 5 minutes
// of the totals of the topics (topic_end), of their sizes (topic_bytes) and of the lag of the groups
// (group_total), on the preset "scale-25000" (25,000 topics of 4 partitions, 2,000 groups). One topic
// in 20 and one group in 20 changed 30 minutes before the last reading (a fall of the production to a
// fifth, a rise of the size to three times, a rise of the lag to twenty times): those cross.
const (
	rcoldLimit   = 60 * time.Second
	rwarmLimit   = 30 * time.Second
	rreplayLimit = 120 * time.Second
	rheapLimit   = 600 << 20 // bytes
)

// seedAgg writes in the store a series of 5 minutes for each key, over [from, to] (Unix seconds, on
// the boundaries of a slice): f gives the integer kept for the key number i at the second t.
func seedAgg(t *testing.T, r *rig, kind string, keys []string, from, to int64, f func(i int, t int64) int64) {
	t.Helper()
	const step = int64(collector.StepAgg)
	const workers, chunk = 8, 1000
	jobs := make(chan [2]int)
	out := make(chan []store.SeriesBlock, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			vals := make([]int64, 86400/step)
			for j := range jobs {
				var blocks []store.SeriesBlock
				for i := j[0]; i < j[1]; i++ {
					for day := series.DayStart(from); day <= to; day += 86400 {
						for k := range vals {
							at := day + int64(k)*step
							vals[k] = series.Missing
							if at >= from && at <= to {
								vals[k] = f(i, at)
							}
						}
						blocks = append(blocks, store.SeriesBlock{Key: keys[i], Start: day, Step: int32(step), Data: series.Encode(day, int32(step), vals)})
					}
				}
				out <- blocks
			}
		}()
	}
	go func() {
		for lo := 0; lo < len(keys); lo += chunk {
			jobs <- [2]int{lo, min(len(keys), lo+chunk)}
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

func meanDur(d []time.Duration) time.Duration {
	var sum time.Duration
	for _, x := range d {
		sum += x
	}
	return (sum / time.Duration(len(d))).Round(time.Millisecond)
}

// peakHeap samples the heap while f runs: the highest it reached (garbage not yet collected included).
func peakHeap(f func()) uint64 {
	var peak atomic.Uint64
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		var m runtime.MemStats
		for {
			runtime.ReadMemStats(&m)
			if m.HeapAlloc > peak.Load() {
				peak.Store(m.HeapAlloc)
			}
			select {
			case <-stop:
				return
			case <-time.After(30 * time.Millisecond):
			}
		}
	}()
	f()
	close(stop)
	<-done
	return peak.Load()
}

func TestRelativeRulesCostAt100kPartitions(t *testing.T) {
	if testing.Short() {
		t.Skip("100,000 partitions, 16 days of series")
	}
	const yamlBase = "clusters:\n  - id: demo\n    name: Demo\n    sim: scale-25000\n"
	const (
		ruleProduced = `    - {name: rel-produced, metric: topic.produced, vs: 1d, op: "<", value: -50, floor: 1}` + "\n"
		ruleBytes    = `    - {name: rel-bytes, metric: topic.bytes, vs: 1d, op: ">", value: 50, floor: 1000000}` + "\n"
		ruleLag      = `    - {name: rel-lag, metric: group.lag_messages, vs: 1d, op: ">", value: 100, floor: 100}` + "\n"
		ruleAbsolute = `    - {name: abs-produced, metric: topic.produced, op: ">", value: 100000}` + "\n"
	)
	begin := time.Now()
	r := rigWith(t, yamlBase)
	c := r.c
	ctx := r.ctx
	setRules := func(rulesYAML string) {
		t.Helper()
		var cfg *config.Config
		var err error
		if rulesYAML == "" {
			cfg, err = config.Parse([]byte(yamlBase))
		} else {
			cfg, err = config.Parse([]byte(yamlBase + "alerts:\n  rules:\n" + rulesYAML))
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := r.reg.SetRules(cfg.Alerts.Rules); err != nil {
			t.Fatal(err)
		}
	}
	c.coll.CollectTopology(ctx)
	c.coll.CollectOffsets(ctx)
	snap := c.coll.Latest()
	topo, off := snap.Topology, snap.Offsets
	if topo == nil || off == nil {
		t.Fatal("no reading")
	}
	parts := 0
	topics := make([]string, len(topo.Topics))
	for i, tp := range topo.Topics {
		parts += len(tp.Partitions)
		topics[i] = tp.Name
	}
	var groups []string
	seen := map[string]bool{}
	for _, l := range c.coll.Live().Lags {
		if !seen[l.Group] {
			seen[l.Group] = true
			groups = append(groups, l.Group)
		}
	}
	t.Logf("the preset: %d topics, %d partitions, %d groups, first reading in %v", len(topics), parts, len(groups), time.Since(begin).Round(time.Millisecond))
	if parts < 100000 || len(groups) == 0 {
		t.Fatalf("%d partitions, %d groups", parts, len(groups))
	}

	// The collector keeps its own readings in its buffers, and what it holds of a slice wins over the store: a
	// slice that it read would be judged on the sim's totals, not on the seed. So the readings are made only in
	// the slice of now, and the clock hops over three slices (no reading on the way) before each cycle that wants
	// a new slice: the slice that the rules read (the last over) and the one before it are the seed's.
	const slice = int64(collector.StepAgg)
	hop := func() {
		d := time.Duration(3*slice-r.clk.Now().Unix()%slice+10) * time.Second
		r.clk.Advance(d)
		c.coll.CollectTopology(ctx)
		c.coll.CollectOffsets(ctx)
	}
	hop()
	now := r.clk.Now().Unix()
	to := now/slice*slice + 3*3600
	from := now/slice*slice - 16*86400 - 3600
	changed := now/slice*slice - 1800
	seedStart := time.Now()
	seedAgg(t, r, collector.KindTopicEnd, topics, from, to, func(i int, at int64) int64 {
		rate := int64(1 + (i*7919)%200)
		base := int64(i) * 1000
		if i%20 == 3 && at > changed {
			return base + rate*(changed-from) + rate/5*(at-changed)
		}
		return base + rate*(at-from)
	})
	seedAgg(t, r, collector.KindTopicBytes, topics, from, to, func(i int, at int64) int64 {
		size := 2_000_000*int64(1+i%50) + (at-from)*int64(100+i%900)
		if i%20 == 5 && at > changed {
			size *= 3
		}
		return size
	})
	seedAgg(t, r, collector.KindGroupTotal, groups, from, to, func(i int, at int64) int64 {
		lag := 1000 + ((at/slice)*31+int64(i)*17)%500
		if i%20 == 9 && at > changed {
			lag *= 20
		}
		return lag
	})
	t.Logf("seed: 3 kinds of series of 5 minutes over 16 days (%d topics, %d groups): %v", len(topics), len(groups), time.Since(seedStart).Round(time.Millisecond))
	reading := func(step time.Duration) {
		r.clk.Advance(step)
		c.coll.CollectOffsets(ctx)
	}
	toNextSlice := hop

	crossed := func(is []diag.Issue) (rulesUp, objects int) {
		for _, is := range is {
			if is.Kind == diag.KindRuleCrossed {
				rulesUp++
				objects += is.Total
				t.Logf("  problem %s: %d objects, first %v", is.Subject, is.Total, is.Items[:min(1, len(is.Items))])
			}
		}
		return
	}
	// cycle is one cycle of the alerts: the problems of the live view, as the alerts read them.
	var lastIssues []diag.Issue
	cycle := func() time.Duration {
		start := time.Now()
		is, known, err := c.liveIssues(ctx)
		d := time.Since(start)
		if err != nil || !known {
			t.Fatalf("cycle: known %v, %v", known, err)
		}
		lastIssues = is
		return d
	}
	warmCycles := func(n int) []time.Duration {
		var out []time.Duration
		for range n {
			reading(15 * time.Second)
			out = append(out, cycle())
		}
		return out
	}

	// 1. The cycle as it is today: no rule. The first one makes the memos of the diagnosis (v16), not counted.
	setRules("")
	first := cycle()
	base := warmCycles(5)
	baseMed := medianOf(base)
	t.Logf("CYCLE without rule: first %v, warm x5 %v, median %v, mean %v", first.Round(time.Millisecond), base, baseMed, meanDur(base))
	// The same hops that the cold cycles of the rules make, without a rule: what the memos of v16 cost after a hop of 15 minutes.
	var baseHops []time.Duration
	for range 3 {
		hop()
		baseHops = append(baseHops, cycle())
	}
	t.Logf("CYCLE without rule, after a hop of three slices x3 %v, median %v", baseHops, medianOf(baseHops))

	// 2. One relative rule, topic.produced vs 1d on the 25,000 topics.
	h0 := heapNow()
	setRules(ruleProduced)
	cold := cycle()
	up, objs := crossed(lastIssues)
	hCold := heapNow()
	set := c.rules.Load()
	cached := 0
	set.rel.mu.Lock()
	for _, f := range set.rel.families {
		cached += len(f.read)
	}
	set.rel.mu.Unlock()
	reads0 := set.rel.reads.Load()
	warm := warmCycles(5)
	warmMed := medianOf(warm)
	if got := set.rel.reads.Load(); got != reads0 {
		t.Errorf("a warm cycle read the series: %d readings after the cold cycle, %d before", got, reads0)
	}
	t.Logf("CYCLE with topic.produced vs 1d, cold (first ever): %v; %d rule up, %d objects", cold.Round(time.Millisecond), up, objs)
	t.Logf("CYCLE with topic.produced vs 1d, warm x5 %v, median %v, mean %v: %.2f times the cycle without rule by the medians, %.2f by the means", warm, warmMed, meanDur(warm), float64(warmMed)/float64(baseMed), float64(meanDur(warm))/float64(meanDur(base)))
	var colds []time.Duration
	for range 3 {
		toNextSlice()
		colds = append(colds, cycle())
	}
	t.Logf("CYCLE with topic.produced vs 1d, cold (first of a slice, cache of the slice before in memory) x3 %v, median %v", colds, medianOf(colds))
	t.Logf("CACHE: %d keys, heap %.1f MiB (before the rule %.1f, after its cold cycle %.1f): %d bytes a key", cached, mibOf(int64(hCold)-int64(h0)), mibOf(int64(h0)), mibOf(int64(hCold)), (int64(hCold)-int64(h0))/int64(max(cached, 1)))
	// the cost of the rule alone, on the problems already read
	ruleAlone := func() time.Duration {
		v := &view{Live: true, At: c.coll.Latest().Topology.At, Topology: c.coll.Latest().Topology, Snapshot: c.coll.Latest()}
		in, _ := c.input(ctx, v)
		start := time.Now()
		c.ruleIssues(v, in)
		return time.Since(start)
	}
	t.Logf("rule alone (ruleIssues), warm: %v", ruleAlone().Round(time.Millisecond))

	// 3. The three relative rules together, and an absolute one for the figure.
	setRules(ruleProduced + ruleBytes + ruleLag)
	hAll0 := heapNow()
	coldAll := cycle()
	upAll, objsAll := crossed(lastIssues)
	hAll := heapNow()
	warmAll := warmCycles(5)
	t.Logf("CYCLE with 3 relative rules (produced, bytes, lag; vs 1d), cold %v, warm median %v (%.2f times); %d rules up, %d objects; cache heap %.1f MiB",
		coldAll.Round(time.Millisecond), medianOf(warmAll), float64(medianOf(warmAll))/float64(baseMed), upAll, objsAll, mibOf(int64(hAll)-int64(hAll0)))
	var coldsAll []time.Duration
	for range 2 {
		toNextSlice()
		coldsAll = append(coldsAll, cycle())
	}
	t.Logf("CYCLE with 3 relative rules, cold (next slices) x2 %v", coldsAll)
	setRules(ruleAbsolute)
	cycle()
	t.Logf("CYCLE with 1 absolute rule (topic.produced > 100000), warm x5 median %v", medianOf(warmCycles(5)))

	// 4. The replay over 15 days, each rule alone, as the route of the rules would make it in the background.
	setRules(ruleProduced + ruleBytes + ruleLag)
	var replayTimes []time.Duration
	for _, rule := range c.rules.Load().rules {
		var out replayOut
		var ok bool
		var err error
		h := heapNow()
		start := time.Now()
		peak := peakHeap(func() { out, ok, err = c.replayThreshold(ctx, rule, c.clk.Now()) })
		d := time.Since(start)
		replayTimes = append(replayTimes, d)
		if err != nil || !ok {
			t.Errorf("replay of %s: ok %v, %v", rule.Name, ok, err)
			continue
		}
		t.Logf("REPLAY %s over 15 days: %v; state %s, capped %v, %d episodes, total %d ms; heap peak +%.1f MiB over %.1f",
			rule.Name, d.Round(time.Millisecond), out.State, out.Capped, out.Count, out.TotalMs, mibOf(int64(peak)-int64(h)), mibOf(int64(h)))
		if out.State != replayOK {
			t.Errorf("replay of %s: %+v", rule.Name, out)
		}
	}
	t.Logf("the whole test: %v", time.Since(begin).Round(time.Second))

	if up == 0 || upAll < 3 {
		t.Errorf("the seed makes no crossing: %d rule up with one rule, %d with three", up, upAll)
	}
	if cold > rcoldLimit || medianOf(colds) > rcoldLimit || coldAll > rcoldLimit {
		t.Errorf("cold cycle: %v, %v, %v over %v", cold, colds, coldAll, rcoldLimit)
	}
	if warmMed > rwarmLimit {
		t.Errorf("warm cycle: %v over %v", warmMed, rwarmLimit)
	}
	for _, d := range replayTimes {
		if d > rreplayLimit {
			t.Errorf("replay: %v over %v", d, rreplayLimit)
		}
	}
	if d := int64(hAll) - int64(hAll0); d > rheapLimit {
		t.Errorf("the cache holds %.1f MiB over %d", mibOf(d), rheapLimit>>20)
	}
}
