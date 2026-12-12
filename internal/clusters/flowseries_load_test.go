package clusters

import (
	"encoding/json"
	"hash/fnv"
	"io"
	"net/http"
	"os"
	"runtime"
	"sort"
	"strconv"
	"sync"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/series"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The barrier of step 2a of lot 3: what the series of every node of a flow cost, before they are
// coded (step 2b). A request that reads them must stay under flowSeriesBarrier, and the heap it takes at its peak must not exceed
// flowSeriesHeapShare of the heap at rest.
const (
	flowSeriesBarrier   = time.Second
	flowSeriesHeapShare = 0.10
)

// flowWindow is a period of the band and the columns it is cut into (lib/period.ts).
type flowWindow struct {
	name string
	span time.Duration
	cols int
}

var flowWindows = []flowWindow{{"24 h", 24 * time.Hour, 96}, {"15 d", 15 * 24 * time.Hour, 90}}

// loadInt reads a whole number from the environment.
func loadInt(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil && v > 0 {
		return v
	}
	return def
}

// flowSeriesRig is a cluster of a preset with the series that a flow reads written for days: the produced rate of every topic
// (topic_end), the read and the lag of every group and topic pair (group_commit, group_lag), at the 5 minutes of the
// collection, and the ends of the partitions of one topic (end) at the minute, 72 hours.
type flowSeriesRig struct {
	r    *rig
	c    *Cluster
	in   diag.Input
	fam  *model.Families
	last int64
	keep func(string) bool
}

// newFlowSeriesRig opens the preset and seeds its series. KONCIERGE_LOAD_SCALE keeps one series in SCALE (a check of the test
// at a small size, never a measure); KONCIERGE_LOAD_DAYS is the days of 5 minutes written (15, the longest window).
func newFlowSeriesRig(t *testing.T, preset string, only func(diag.GroupLag) bool, zoomed func(*source.Topology) string) *flowSeriesRig {
	t.Helper()
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: "+preset+"\n")
	c := r.c
	c.coll.CollectTopology(r.ctx)
	c.coll.CollectOffsets(r.ctx)
	r.clk.Advance(15 * time.Second)
	c.coll.CollectOffsets(r.ctx)
	snap := c.coll.Latest()
	v := &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap}
	in, err := c.input(r.ctx, v)
	if err != nil {
		t.Fatal(err)
	}
	scale := loadInt("KONCIERGE_LOAD_SCALE", 1)
	days := loadInt("KONCIERGE_LOAD_DAYS", 15)
	g := &flowSeriesRig{r: r, c: c, in: in, fam: model.NewFamilies(c.Cfg.Families), last: c.clk.Now().Unix()/300*300 - 300}
	g.keep = func(key string) bool {
		if scale == 1 {
			return true
		}
		h := fnv.New32a()
		h.Write([]byte(key))
		return int(h.Sum32())%scale == 0
	}
	begin := time.Now()
	var blocks []store.SeriesBlock
	flush := func(kind string) {
		if len(blocks) > 0 {
			if err := c.hist.PutSeries(r.ctx, kind, blocks); err != nil {
				t.Fatal(err)
			}
			blocks = blocks[:0]
		}
	}
	first := g.last - int64(days)*86400
	// A counter that grows by rate a slot, a lag that swings: what the collection leaves, in the sizes of the preset.
	put := func(kind, key string, i int, counter bool) {
		for day := series.DayStart(first); day <= g.last; day += 86400 {
			vals := make([]int64, 288)
			for j := range vals {
				vals[j] = series.Missing
				if ts := day + int64(j)*300; ts >= first && ts <= g.last {
					n := (ts - first) / 300
					if counter {
						vals[j] = 1_000_000 + n*int64(50+(i%40)*10)
					} else {
						vals[j] = int64(1000 + (i%97)*10 + (j%24)*3)
					}
				}
			}
			blocks = append(blocks, store.SeriesBlock{Key: key, Start: day, Step: collector.StepAgg, Data: series.Encode(day, collector.StepAgg, vals)})
		}
		if len(blocks) >= 4000 {
			flush(kind)
		}
	}
	topics := 0
	for i, tp := range snap.Topology.Topics {
		if !tp.Internal && g.keep(tp.Name) {
			put(collector.KindTopicEnd, tp.Name, i, true)
			topics++
		}
	}
	flush(collector.KindTopicEnd)
	pairs := 0
	for _, kind := range []string{collector.KindGroupCommit, collector.KindGroupLag} {
		for i, l := range in.Lags {
			if key := l.Group + "|" + l.Topic; (only == nil || only(l)) && g.keep(key) {
				put(kind, key, i, kind == collector.KindGroupCommit)
				if kind == collector.KindGroupCommit {
					pairs++
				}
			}
		}
		flush(kind)
	}
	// The ends of the partitions of the topic zoomed, at the minute, for the 72 hours of the coarse retention.
	parts := 0
	partitionsOf := ""
	if zoomed != nil {
		partitionsOf = zoomed(snap.Topology)
	}
	if tp := snap.Topology.Topic(partitionsOf); tp != nil {
		start := g.last - 72*3600
		for _, p := range tp.Partitions {
			key := source.PartitionKey(tp.Name, p.ID)
			for h := series.HourStart(start); h <= g.last; h += 3600 {
				vals := make([]int64, 60)
				for j := range vals {
					vals[j] = 5_000_000 + (h+int64(j)*60-start)/60*int64(100+int(p.ID)%9)
				}
				blocks = append(blocks, store.SeriesBlock{Key: key, Start: h, Step: collector.StepCoarse, Data: series.Encode(h, collector.StepCoarse, vals)})
			}
			parts++
			if len(blocks) >= 4000 {
				flush(collector.KindEnd)
			}
		}
		flush(collector.KindEnd)
	}
	t.Logf("%s: %d topics, %d groups, %d pairs in the preset; seed (1 in %d): %d topic_end, %d pairs of group_commit and group_lag, %d partitions of %s, %d days, %v",
		preset, len(snap.Topology.Topics), len(in.Lags), len(in.Lags), scale, topics, pairs, parts, partitionsOf, days, time.Since(begin).Round(time.Millisecond))
	return g
}

// heapPeak runs f and gives the highest heap it saw, above the heap at rest after a collection.
func heapPeak(f func()) (rest, peak uint64) {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	rest, peak = m.HeapAlloc, m.HeapAlloc
	stop, done := make(chan struct{}), make(chan struct{})
	var mu sync.Mutex
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			case <-time.After(5 * time.Millisecond):
				var s runtime.MemStats
				runtime.ReadMemStats(&s)
				mu.Lock()
				peak = max(peak, s.HeapAlloc)
				mu.Unlock()
			}
		}
	}()
	f()
	close(stop)
	<-done
	var s runtime.MemStats
	runtime.ReadMemStats(&s)
	mu.Lock()
	defer mu.Unlock()
	return rest, max(peak, s.HeapAlloc)
}

// measure plays one request of a flow, as the screen asks it, over the windows: the request alone (the median of 5), then with its
// curves cold (the first one) and hot (the median of 5 more, each at another slot so that the memo does not answer), and the heap the
// curves take at the peak, above that of the request alone. The bounds are those of the server (1,000 series a request, 200 a curve).
func (g *flowSeriesRig) measure(t *testing.T, name, url string) {
	t.Helper()
	get := func(query string) (time.Duration, []byte) {
		start := time.Now()
		resp, err := http.Get(g.r.http.URL + "/api/v1/clusters/demo/flow?" + url + query)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("flow: %d %.200s", resp.StatusCode, b)
		}
		return time.Since(start), b
	}
	var base []time.Duration
	for range 5 {
		d, _ := get("")
		base = append(base, d)
	}
	sort.Slice(base, func(i, j int) bool { return base[i] < base[j] })
	baseRest, basePeak := heapPeak(func() { get("") })
	now := g.r.clk.Now()
	for _, w := range flowWindows {
		at := func(back time.Duration) string {
			to := now.Add(-back)
			return "&series=1&cols=" + strconv.Itoa(w.cols) + "&from=" + strconv.FormatInt(to.Add(-w.span).UnixMilli(), 10) + "&to=" + strconv.FormatInt(to.UnixMilli(), 10)
		}
		var cold time.Duration
		var body []byte
		rest, peak := heapPeak(func() { cold, body = get(at(0)) })
		var hot []time.Duration
		for i := 1; i <= 5; i++ {
			d, _ := get(at(time.Duration(i) * 5 * time.Minute))
			hot = append(hot, d)
		}
		sort.Slice(hot, func(i, j int) bool { return hot[i] < hot[j] })
		var got struct {
			Produced map[string]FlowCurve `json:"produced_series"`
			Read     map[string]FlowCurve `json:"read_series"`
			Lag      map[string]FlowCurve `json:"lag_series"`
		}
		if err := json.Unmarshal(body, &got); err != nil {
			t.Fatal(err)
		}
		full, partial, na := 0, 0, 0
		for _, m := range []map[string]FlowCurve{got.Produced, got.Read, got.Lag} {
			for _, c := range m {
				switch {
				case c.Na != "":
					na++
				case c.Partial != nil:
					partial++
				default:
					full++
				}
			}
		}
		extra := (float64(peak-min(peak, rest)) - float64(basePeak-min(basePeak, baseRest))) / float64(rest)
		t.Logf("%s, %s: request alone %v; with the curves cold %v, hot %v; %d curves, %d of the busiest, %d without; %d bytes; heap +%.1f %% of %d MiB",
			name, w.name, base[2].Round(time.Millisecond), cold.Round(time.Millisecond), hot[2].Round(time.Millisecond), full, partial, na, len(body), extra*100, rest>>20)
		if cold > flowSeriesBarrier {
			t.Errorf("BARRIER %s, %s: the request takes %v cold with its curves, over %v", name, w.name, cold.Round(time.Millisecond), flowSeriesBarrier)
		}
		if extra > flowSeriesHeapShare {
			t.Errorf("BARRIER %s, %s: the curves take %.1f %% of the heap at rest, over %.0f %%", name, w.name, extra*100, flowSeriesHeapShare*100)
		}
	}
}

// TestLoadFlowSeriesCost is step 2a of lot 3: it measures what the series of every node of a flow cost at the size of the large
// preset (25,000 topics, 2,000 groups), at 24 h and at 15 d, cold then hot, against the barrier (a request under 1 s, a heap
// within 10 % of the heap at rest). Nothing of it is in the server yet: the test reads the series that step 2b would read, with the
// reads and the cut into columns of the band that it would make. The plan holds the command, run with the machine at rest.
//
// Run with the command of the plan; KONCIERGE_LOAD_SCALE keeps one series in N for a
// check of the test at a small size, which is not a measure.
func TestLoadFlowSeriesCost(t *testing.T) {
	if os.Getenv("KONCIERGE_LOAD") == "" {
		t.Skip("KONCIERGE_LOAD not set")
	}
	// The topic with the most partitions is zoomed on: its partitions are the ones whose ends are written.
	var big string
	g := newFlowSeriesRig(t, "large", nil, func(topo *source.Topology) string {
		n := 0
		for _, tp := range topo.Topics {
			if !tp.Internal && len(tp.Partitions) > n {
				big, n = tp.Name, len(tp.Partitions)
			}
		}
		return big
	})
	n := len(g.in.Topology.Topic(big).Partitions)
	perFamily, perGroup := map[string]int{}, map[string]int{}
	widest, family := "", ""
	for _, l := range g.in.Lags {
		perGroup[l.Group]++
		if perGroup[l.Group] > perGroup[widest] {
			widest = l.Group
		}
		perFamily[g.fam.Topic(l.Topic)]++
		if perFamily[g.fam.Topic(l.Topic)] > perFamily[family] {
			family = g.fam.Topic(l.Topic)
		}
	}
	t.Logf("the largest family %s (%d pairs), the group that reads the most %s (%d topics), the topic with the most partitions %s (%d)", family, perFamily[family], widest, perGroup[widest], big, n)
	for _, q := range []struct{ name, url string }{
		{"the cluster by families", "level=families"},
		{"the cluster by topics", "level=topics"},
		{"the largest family", "family=" + family},
		{"the topic with the most partitions", "topic=" + big},
		{"the group that reads the most topics", "group=" + widest},
		{"the cluster by topics, physical, with the members", "level=topics&view=physical&members=1"},
	} {
		g.measure(t, q.name, q.url)
	}
}

// TestLoadFlowSeriesCostWide is the same for the group that reads 2,000 topics (the wide preset): the 4,000 series of its two
// kinds, which the cap of 200 pairs a node leaves without a curve, read all the same to say what that cap spares.
func TestLoadFlowSeriesCostWide(t *testing.T) {
	if os.Getenv("KONCIERGE_LOAD") == "" {
		t.Skip("KONCIERGE_LOAD not set")
	}
	g := newFlowSeriesRig(t, "wide", func(l diag.GroupLag) bool { return l.Group == "ingest" }, nil)
	for _, q := range []struct{ name, url string }{
		{"the group ingest", "group=ingest"},
		{"the cluster by topics", "level=topics"},
	} {
		g.measure(t, q.name, q.url)
	}
}
