package clusters

import (
	"os"
	"sort"
	"strconv"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/series"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// TestLoadBrokersVolume measures what GET /brokers costs live at the size of the large preset (100,000 partitions): the
// volume of the brokers is estimated from the messages per second of every partition and the size of its replicas. The
// screen "Volume" polls the route every 10 s, and the assistant calls it too, so a call after the first must not read
// the 100,000 partitions again. The ends of every partition are written for KONCIERGE_LOAD_HOURS hours (24 by default, the
// window of the rates) at one point a minute.
//
// Measured on the VM (21/11, under nice, 100,000 partitions, 24 hours of ends): before the memo of the volume, the first
// call 10.6 s (the day of series read) and each of the next ones 115 ms, the route 184 ms; with it, the first call 10.2 s
// (the series, which the warming now reads at the start) and the next ones under 1 ms, the route 1 ms. A call after the
// rates were kept for rateKept (5 min) reads the day again: that call alone is slow, as it is for the placement.
//
// Run with: KONCIERGE_LOAD=1 nice -n 15 go test ./internal/clusters/ -run TestLoadBrokersVolume -v -timeout 30m
func TestLoadBrokersVolume(t *testing.T) {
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
	topo, off := snap.Topology, snap.Offsets
	partitions := 0
	for i := range topo.Topics {
		partitions += len(topo.Topics[i].Partitions)
	}

	hours := int64(24)
	if v, err := strconv.Atoi(os.Getenv("KONCIERGE_LOAD_HOURS")); err == nil && v > 0 {
		hours = int64(v)
	}
	begin := time.Now()
	now := off.At / 1000
	first := series.SpanStart(now-hours*3600, 3600)
	var blocks []store.SeriesBlock
	flush := func() {
		if err := c.hist.PutSeries(r.ctx, collector.KindEnd, blocks); err != nil {
			t.Fatal(err)
		}
		blocks = blocks[:0]
	}
	n := 0
	for i := range topo.Topics {
		for _, p := range topo.Topics[i].Partitions {
			key := source.PartitionKey(topo.Topics[i].Name, p.ID)
			rate := int64(1 + n%50)
			for hour := first; hour <= now; hour += 3600 {
				vals := make([]int64, 60)
				for j := range vals {
					vals[j] = series.Missing
					if ts := hour + int64(j)*60; ts >= now-hours*3600 && ts <= now {
						vals[j] = 1_000_000 + rate*(ts-(now-hours*3600))
					}
				}
				blocks = append(blocks, store.SeriesBlock{Key: key, Start: hour, Step: 60, Data: series.Encode(hour, 60, vals)})
			}
			n++
			if len(blocks) >= 8000 {
				flush()
			}
		}
	}
	flush()
	t.Logf("%d partitions, %d h of ends written in %v", partitions, hours, time.Since(begin).Round(time.Second))

	// The function alone: the first call reads the series, the next ones add up the 100,000 partitions again, or not.
	var took []time.Duration
	for range 6 {
		start := time.Now()
		out := c.brokerVolumes(r.ctx, topo, off, &snap)
		took = append(took, time.Since(start))
		if len(out) == 0 || out[0].BytesIn == nil {
			t.Fatalf("no volume: %+v", out)
		}
	}
	cold := took[0]
	rest := append([]time.Duration(nil), took[1:]...)
	sort.Slice(rest, func(i, j int) bool { return rest[i] < rest[j] })
	t.Logf("brokerVolumes: first call %v, the next ones %v (median of 5, max %v)", cold.Round(time.Millisecond), rest[2].Round(time.Millisecond), rest[4].Round(time.Millisecond))

	// The route, as the screen polls it.
	var route []time.Duration
	for range 5 {
		start := time.Now()
		var got volumeAnswer
		if status := r.get("/api/v1/clusters/demo/brokers", &got); status != 200 || len(got.Volume) == 0 {
			t.Fatalf("brokers: %d", status)
		}
		route = append(route, time.Since(start))
	}
	sort.Slice(route, func(i, j int) bool { return route[i] < route[j] })
	t.Logf("GET /brokers: median of 5 %v (max %v)", route[2].Round(time.Millisecond), route[4].Round(time.Millisecond))
}
