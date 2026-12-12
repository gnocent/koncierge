package main

import (
	"context"
	"fmt"
	"math"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/series"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// A day of readings of the end of each partition of the topic of 1,200 partitions of the
// simulated cluster `timeline` (preset timeline), at the coarse step, so that its axis of time
// has something to draw (timeline.spec.ts) without waiting a day for it. The log of the simulated
// topic does not move: each series rises to the end that the simulator will say, with a rate that
// follows the hours of a day and a share of its own to each partition.
const (
	daySpan = 24 * time.Hour
	// produced is the share of the log that the last day produced, from 0.3 to 0.8 by partition.
	producedLeast, producedMost = 0.3, 0.8
)

func seedTimeline(ctx context.Context, data, cluster string) error {
	sc, err := sim.New("timeline", clock.Real{})
	if err != nil {
		return err
	}
	topo, err := sc.Topology(ctx)
	if err != nil {
		return err
	}
	if topo.Topic(sim.TimelineTopic) == nil {
		return fmt.Errorf("the preset timeline has no topic %s", sim.TimelineTopic)
	}
	ends, err := sc.Offsets(ctx, []string{sim.TimelineTopic}, nil)
	if err != nil {
		return err
	}
	ret := config.Retention{Fine: 3 * time.Hour, Coarse: 72 * time.Hour, Aggregates: 15 * 24 * time.Hour, Topology: 15 * 24 * time.Hour}
	hist, err := store.OpenHistory(ctx, data, cluster, clock.Real{}, ret)
	if err != nil {
		return err
	}
	defer hist.Close()
	step := int64(collector.StepCoarse)
	to := time.Now().Unix() / step * step
	from := to - int64(daySpan/time.Second)
	var blocks []store.SeriesBlock
	for p, last := range ends.End[sim.TimelineTopic] {
		share := producedLeast + (producedMost-producedLeast)*float64((int(p)*37)%100)/100
		for hour := series.HourStart(from); hour <= to; hour += 3600 {
			vals := make([]int64, 3600/step)
			for i := range vals {
				vals[i] = series.Missing
				if t := hour + int64(i)*step; t >= from && t <= to {
					u := float64(t-from) / float64(to-from)
					// The rate of a day, 1 + 0.5 sin, summed: 1 at the end of the day.
					g := u + (1-math.Cos(2*math.Pi*u))/(4*math.Pi)
					vals[i] = last - int64(math.Round(share*float64(last)*(1-g)))
				}
			}
			blocks = append(blocks, store.SeriesBlock{Key: source.PartitionKey(sim.TimelineTopic, p), Start: hour, Step: int32(step), Data: series.Encode(hour, int32(step), vals)})
		}
	}
	return hist.PutSeries(ctx, collector.KindEnd, blocks)
}
