// Command seed writes, in the history of a cluster, three days of readings of disks that
// fill, so that the projection of the disks (internal/diag/saturation.go) has a trend to
// follow without waiting a day for it. It is for the end-to-end tests: serve.sh runs it on the
// cluster `saturation` before the server starts. The simulated cluster `agents` is at 92 % on
// broker 5 and on its file system /data/broker-5 of kafka-b; these two lines end there and
// rise 2 points a day, which is a full disk in four days. It also writes, in the history of the
// cluster `meta`, eighteen minutes of captures with the events that the log of metadata dates
// (meta.go), and fifteen days of the history of the connectors of the cluster `histoire` (connect.go).
package main

import (
	"context"
	"flag"
	"fmt"
	"math"
	"os"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/hostmetrics"
	"koncierge/internal/series"
	"koncierge/internal/store"
)

const (
	back   = 72 * time.Hour
	level  = 0.92 // where the simulated disks are
	perDay = 0.02
	// capacity is the disk of a broker of the simulated cluster (2 TiB, sim.defaultDisk): broker_disk holds level x capacity in bytes.
	capacity = float64(2 << 40)
	step     = int64(collector.StepAgg)
)

func main() {
	data := flag.String("data", "", "the data directory of the server")
	cluster := flag.String("cluster", "saturation", "the cluster whose disks fill (empty: none)")
	long := flag.String("timeline", "timeline", "the cluster that has a day of readings of a topic of 1,200 partitions (empty: none)")
	meta := flag.String("meta", "", "the cluster that has eighteen minutes of a journal of events dated by the log of metadata (none by default)")
	lost := flag.String("lost", "", "the cluster, at a closed address, whose history holds three captures read by an earlier run (none by default)")
	conn := flag.String("connect", "", "the cluster, with a simulated Connect, whose connectors have fifteen days of history (none by default)")
	split := flag.String("split", "", "the cluster of the preset split31, whose topics have a day of readings of their ends (none by default)")
	t32 := flag.String("topics32", "", "the cluster of the preset topics32, whose topics have fifteen days of ends and sizes (none by default)")
	cl := flag.String("clients", "", "the cluster of the preset clients, whose groups have ten days of readings of their clients (none by default)")
	chrono := flag.String("chronicle", "", "the cluster of the preset small that holds the cases of the chronicle (a change and its gesture, a note, a hole, a pile; none by default)")
	upg := flag.String("upgrade", "", "the cluster of the preset upgradepast, whose first reading of the versions (twelve brokers on 3.9) is written before the replay (none by default)")
	flag.Parse()
	if err := run(*data, *cluster, *long, *meta, *lost, *conn, *split, *t32, *cl, *chrono, *upg); err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
}

func run(data, cluster, long, meta, lost, conn, split, t32, cl, chrono, upg string) error {
	if data == "" {
		return fmt.Errorf("-data is required")
	}
	ctx := context.Background()
	if long != "" {
		if err := seedTimeline(ctx, data, long); err != nil {
			return err
		}
	}
	if meta != "" {
		if err := seedMeta(ctx, data, meta, time.Now()); err != nil {
			return err
		}
	}
	if lost != "" {
		if err := seedLost(ctx, data, lost, time.Now()); err != nil {
			return err
		}
	}
	if split != "" {
		if err := seedSplit(ctx, data, split, time.Now()); err != nil {
			return err
		}
	}
	if t32 != "" {
		if err := seedTopics32(ctx, data, t32, time.Now()); err != nil {
			return err
		}
	}
	if chrono != "" {
		if err := seedChronicle(ctx, data, chrono, time.Now().Truncate(time.Minute)); err != nil {
			return err
		}
	}
	if upg != "" {
		if err := seedUpgrade(ctx, data, upg, time.Now()); err != nil {
			return err
		}
	}
	if cl != "" {
		if err := seedClients(ctx, data, cl, time.Now()); err != nil {
			return err
		}
	}
	if conn != "" {
		if err := seedConnect(ctx, data, conn, time.Now()); err != nil {
			return err
		}
	}
	if cluster == "" {
		return nil
	}
	ret := config.Retention{Fine: 3 * time.Hour, Coarse: 72 * time.Hour, Aggregates: 15 * 24 * time.Hour, Topology: 15 * 24 * time.Hour}
	hist, err := store.OpenHistory(ctx, data, cluster, clock.Real{}, ret)
	if err != nil {
		return err
	}
	defer hist.Close()
	now := time.Now()
	from := now.Add(-back).Unix() / step * step
	to := now.Unix() / step * step
	fs := collector.HostSeriesKey("kafka-b", hostmetrics.Key{Metric: collector.HostFSUsed, Item: "/data/broker-5"})
	for _, w := range []struct {
		kind, key string
		scale     float64
	}{{collector.KindBrokerDiskRatio, "5", collector.MetricScale}, {collector.KindHostMetric, fs, collector.MetricScale}, {collector.KindBrokerDisk, "5", capacity}} {
		kind, key := w.kind, w.key
		var blocks []store.SeriesBlock
		for day := series.DayStart(from); day <= to; day += 86400 {
			vals := make([]int64, 86400/step)
			for i := range vals {
				t := day + int64(i)*step
				vals[i] = series.Missing
				if t >= from && t <= to {
					v := level - perDay*float64(to-t)/86400
					vals[i] = int64(math.Round(v * w.scale))
				}
			}
			blocks = append(blocks, store.SeriesBlock{Key: key, Start: day, Step: int32(step), Data: series.Encode(day, int32(step), vals)})
		}
		if err := hist.PutSeries(ctx, kind, blocks); err != nil {
			return err
		}
	}
	return nil
}
