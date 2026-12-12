package clusters

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/series"
	"koncierge/internal/store"
)

// TestLoadUsualPass measures the first pass of the usual values at the size of the large preset: 25,000
// topics (topic_end), 1,500 groups reading 3 topics each (group_commit, 4,500 pairs) with their total lag
// (group_total), 9 days of series of 5 minutes. It times the reading with no memo, and takes the heap at its
// peak and once the pass is kept. KONCIERGE_LOAD_SCALE divides the number of topics and groups.
//
// Run with: KONCIERGE_LOAD=1 nice -n 15 go test ./internal/clusters/ -run TestLoadUsualPass -v -timeout 30m
func TestLoadUsualPass(t *testing.T) {
	if os.Getenv("KONCIERGE_LOAD") == "" {
		t.Skip("KONCIERGE_LOAD not set")
	}
	scale := 1
	if v, err := strconv.Atoi(os.Getenv("KONCIERGE_LOAD_SCALE")); err == nil && v > 1 {
		scale = v
	}
	topics, groups, perGroup, days := 25000/scale, 1500/scale, 3, 9
	r := newRig(t)
	r.c.usualZone = usualTestZone
	start := time.Now()
	totals := map[string][]int64{}
	var keys []string
	for i := 0; i < topics; i++ {
		keys = append(keys, fmt.Sprintf("t%05d", i))
	}
	pairs := make([]string, 0, groups*perGroup)
	for g := 0; g < groups; g++ {
		for j := 0; j < perGroup; j++ {
			pairs = append(pairs, fmt.Sprintf("g%04d|t%05d", g, (g*perGroup+j)%topics))
		}
	}
	ctx := context.Background()
	const step = int64(collector.StepAgg)
	// One day at a time, all the keys of a kind in a few batches.
	write := func(kind string, names []string, gauge bool, day int64, f func(i int, t int64) int64) {
		var blocks []store.SeriesBlock
		flush := func() {
			if err := r.c.hist.PutSeries(ctx, kind, blocks); err != nil {
				t.Fatal(err)
			}
			blocks = blocks[:0]
		}
		for i, key := range names {
			vals := make([]int64, 86400/step)
			tot := totals[kind+key]
			if tot == nil {
				tot = []int64{1_000_000}
				totals[kind+key] = tot
			}
			for s := range vals {
				ts := day + int64(s)*step
				if gauge {
					vals[s] = f(i, ts)
				} else {
					tot[0] += f(i, ts) * step
					vals[s] = tot[0]
				}
			}
			blocks = append(blocks, store.SeriesBlock{Key: key, Start: day, Step: int32(step), Data: series.Encode(day, int32(step), vals)})
			if len(blocks) == 4000 {
				flush()
			}
		}
		flush()
	}
	// A rate with the shape of a day: 1 to 50 per second by key, twice as much in the afternoon.
	rate := func(i int, ts int64) int64 {
		h := (ts%86400)/3600 + 2
		return int64(1+i%50) * (1 + int64(h)/12)
	}
	first := series.DayStart(t0.AddDate(0, 0, -days).Unix())
	for d := 0; d <= days; d++ {
		day := first + int64(d)*86400
		write(collector.KindTopicEnd, keys, false, day, rate)
		write(collector.KindGroupCommit, pairs, false, day, rate)
		gnames := make([]string, groups)
		for g := range gnames {
			gnames[g] = fmt.Sprintf("g%04d", g)
		}
		write(collector.KindGroupTotal, gnames, true, day, func(i int, ts int64) int64 { return int64(i)*10 + (ts%86400)/60 })
	}
	t.Logf("%d topics, %d groups, %d pairs, %d days written in %s", topics, groups, len(pairs), days, time.Since(start).Round(time.Second))

	runtime.GC()
	var base runtime.MemStats
	runtime.ReadMemStats(&base)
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
			case <-time.After(20 * time.Millisecond):
			}
		}
	}()
	begin := time.Now()
	p, err := r.c.readUsual(ctx, t0)
	took := time.Since(begin)
	close(stop)
	<-done
	if err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	mb := func(b uint64) float64 { return float64(b) / (1 << 20) }
	t.Logf("first pass: %s for %d topics, %d groups; heap at its peak +%.0f MB over the %.0f MB before, kept +%.0f MB",
		took.Round(time.Millisecond), len(p.topics), len(p.read), mb(peak.Load())-mb(base.HeapAlloc), mb(base.HeapAlloc), mb(after.HeapAlloc)-mb(base.HeapAlloc))
	if took > usualBound {
		t.Errorf("the first pass took %s, over the bound of %s", took, usualBound)
	}
	if len(p.topics) != topics || len(p.read) != groups || len(p.lag) != groups {
		t.Errorf("pass holds %d topics, %d groups reading, %d groups lagging; want %d, %d, %d", len(p.topics), len(p.read), len(p.lag), topics, groups, groups)
	}
	if g := p.group("g0000"); g == nil || g.Read == nil || g.Read.Value == nil || g.ReadP95 == nil || g.ReadP95.Value == nil {
		t.Errorf("group g0000 = %+v", g)
	}
}
