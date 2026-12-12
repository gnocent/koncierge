package main

import (
	"context"
	"fmt"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/series"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// A day of readings of the end of each partition of the topics of the preset split31 (lot C3a of v31), at the coarse step, so that
// the day's mean rate (what the verdicts on the number of partitions stand on) is the rate that the preset says (sim.Split31Plan),
// without waiting a day for it. Each series rises to the end that the simulator says now, at the rate of its partition (the rate of
// the topic shared by the weights), the same as the simulator goes on at.
func seedSplit(ctx context.Context, data, cluster string, now time.Time) error {
	sc, err := sim.New("split31", clock.Real{})
	if err != nil {
		return err
	}
	var topics []string
	for _, d := range sim.Split31Plan() {
		topics = append(topics, d.Topic)
	}
	sample, err := sc.Offsets(ctx, topics, nil)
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
	to := now.Unix() / step * step
	from := to - int64(daySpan/time.Second)
	var blocks []store.SeriesBlock
	for _, d := range sim.Split31Plan() {
		ends := sample.End[d.Topic]
		if len(ends) == 0 {
			return fmt.Errorf("the preset split31 has no topic %s", d.Topic)
		}
		sum := float64(len(ends))
		if d.Weights != nil {
			sum = 0
			for _, w := range d.Weights {
				sum += w
			}
		}
		for p, last := range ends {
			share := 1 / float64(len(ends))
			if d.Weights != nil {
				share = d.Weights[p] / sum
			}
			rate := d.Rate * share
			for hour := series.HourStart(from); hour <= to; hour += 3600 {
				vals := make([]int64, 3600/step)
				for i := range vals {
					vals[i] = series.Missing
					if t := hour + int64(i)*step; t >= from && t <= to {
						vals[i] = max(last-int64(rate*float64(to-t)), 0)
					}
				}
				blocks = append(blocks, store.SeriesBlock{Key: source.PartitionKey(d.Topic, p), Start: hour, Step: int32(step), Data: series.Encode(hour, int32(step), vals)})
			}
		}
	}
	return hist.PutSeries(ctx, collector.KindEnd, blocks)
}
