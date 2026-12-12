package clusters

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/series"
	"koncierge/internal/store"
)

// orgHeatBound is how long a grid of the lists may take over 15 days at the size of the large preset.
const orgHeatBound = 2 * time.Second

// TestLoadOrgHeat measures the grid of the view « Temporel » of the lists at the size of the large preset (25,000 topics, 2,000
// groups): every measure, for the families and for the topics, over 15 days in 90 columns, each under orgHeatBound. The four series
// (topic_bytes, topic_end, group_commit, group_lag) are written for 15 days at 5 minutes, as the collection leaves them.
//
// Measured on the VM (23/11, under nice, the machine busy with other work): reading and decoding the 25,000 series of topic_end over
// 15 days (425,000 blocks, 108 million points) takes 6.7 s, 2.9 s of them to fetch the blocks; a grid takes 7 to 8 s for the families
// and the topics by size or produced, 3.5 to 5 s by read (11,577 series) and 7.5 to 9 s by lag (two readings): the bound of 2 s
// is not met by reading every series of the period at each request.
//
// Run with: KONCIERGE_LOAD=1 nice -n 15 go test ./internal/clusters/ -run TestLoadOrgHeat -v -timeout 60m
func TestLoadOrgHeat(t *testing.T) {
	if os.Getenv("KONCIERGE_LOAD") == "" {
		t.Skip("KONCIERGE_LOAD not set")
	}
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: large\n")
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
	t.Logf("the preset: %d topics, %d pairs", len(snap.Topology.Topics), len(in.Lags))

	const days = 15
	last := c.clk.Now().Unix()/300*300 - 300
	begin := time.Now()
	var blocks []store.SeriesBlock
	flush := func(kind string) {
		if err := c.hist.PutSeries(r.ctx, kind, blocks); err != nil {
			t.Fatal(err)
		}
		blocks = blocks[:0]
	}
	// A counter rises by 50 a slice and a topic by its own amount; a value wanders.
	put := func(kind, key string, i int, counter bool) {
		for day := series.DayStart(last - days*86400); day <= last; day += 86400 {
			vals := make([]int64, 288)
			for j := range vals {
				vals[j] = series.Missing
				if ts := day + int64(j)*300; ts >= last-days*86400 && ts <= last {
					n := (ts - (last - days*86400)) / 300
					if counter {
						vals[j] = n * int64(50+i%40)
					} else {
						vals[j] = int64(1000 + (i%97)*10 + (j%24)*3)
					}
				}
			}
			blocks = append(blocks, store.SeriesBlock{Key: key, Start: day, Step: 300, Data: series.Encode(day, 300, vals)})
		}
		if len(blocks) >= 4000 {
			flush(kind)
		}
	}
	for i, tp := range snap.Topology.Topics {
		put(collector.KindTopicBytes, tp.Name, i, false)
	}
	flush(collector.KindTopicBytes)
	for i, tp := range snap.Topology.Topics {
		put(collector.KindTopicEnd, tp.Name, i, true)
	}
	flush(collector.KindTopicEnd)
	for i, l := range in.Lags {
		put(collector.KindGroupCommit, l.Group+"|"+l.Topic, i, true)
	}
	flush(collector.KindGroupCommit)
	for i, l := range in.Lags {
		put(collector.KindGroupLag, l.Group+"|"+l.Topic, i, false)
	}
	flush(collector.KindGroupLag)
	t.Logf("seed: 4 series, %d days, %v", days, time.Since(begin).Round(time.Second))

	// The window ends now, as the screen asks it: the slice in progress of a counter is settled too.
	to := c.clk.Now()
	{ // The floor of any reading of a counter of the topics over the period: the blocks fetched, then decoded, and nothing done with them.
		st := time.Now()
		n, pts := 0, 0
		_ = c.coll.EachBlock(r.ctx, collector.KindTopicEnd, collector.StepAgg, last-days*86400, last, func(key string, b series.Block) { n++; pts += len(b.Points(last-days*86400, last+1)) })
		t.Logf("floor: %d blocks, %d points, %v", n, pts, time.Since(st).Round(time.Millisecond))
		st = time.Now()
		_ = c.coll.EachBlock(r.ctx, collector.KindTopicEnd, collector.StepAgg, last-days*86400, last, func(key string, b series.Block) { n++ })
		t.Logf("floor without points: %v", time.Since(st).Round(time.Millisecond))
	}
	// Each measure is read over a day (96 columns) and over 15 days (90): the first request is cold (the store has not read these blocks
	// since the seed), the next two are warm; the load of the machine is said before and after.
	for _, span := range []struct {
		name string
		d    time.Duration
		cols int
	}{{"24 h", 24 * time.Hour, 96}, {"15 d", days * 24 * time.Hour, 90}} {
		t.Logf("%s: load of the machine before: %s", span.name, loadAverage())
		for _, of := range []string{"families", "topics"} {
			for _, by := range []string{"size", "produced", "read", "lag"} {
				var took [3]time.Duration
				var g orgOut
				for i := range took {
					start := time.Now()
					g = orgOut{}
					status := r.get(fmt.Sprintf("/api/v1/clusters/demo/org-heat?of=%s&by=%s&cols=%d&from=%d&to=%d", of, by, span.cols, to.Add(-span.d).UnixMilli(), to.UnixMilli()), &g)
					took[i] = time.Since(start)
					if status != 200 || len(g.Rows) == 0 {
						t.Errorf("%s %s by %s: %d, %d rows", span.name, of, by, status, len(g.Rows))
					}
				}
				warm := min(took[1], took[2])
				t.Logf("%s %s by %s: cold %v, warm %v, %d rows of %d, others %v", span.name, of, by, took[0].Round(time.Millisecond), warm.Round(time.Millisecond), len(g.Rows), g.Total, g.Rest != nil)
				if slowdown == 1 && warm > orgHeatBound {
					t.Errorf("%s %s by %s: warm %v, over %v", span.name, of, by, warm, orgHeatBound)
				}
			}
		}
		t.Logf("%s: load of the machine after: %s", span.name, loadAverage())
	}
}

// loadAverage is the load of the machine as the system says it: the three averages and the runnable tasks.
func loadAverage() string {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(b))
}
