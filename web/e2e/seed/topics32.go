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
	"koncierge/internal/store"
)

// topics32Rate is, for the topics of the preset topics32 that grow (lot C3b of v32), the messages written a second, and the size of one
// message with its three replicas: fifteen days of the ends and of the sizes of the topics (the aggregates, 5 minutes) are written so that the
// profile and the growth have something to say without waiting for them. The others stay flat, at their end of now.
var topics32Rate = map[string]struct{ rate, bytes float64 }{
	sim.Topics32Future: {120, 3 * 1024},
	"capteurs.iot":     {300, 3 * 256},
	"ventes.limite":    {5, 3 * 512},
}

// seedTopics32 writes the history of the topics of the preset topics32: the end of each topic rises to the one the simulator says now at the
// rate above, and its size with it.
func seedTopics32(ctx context.Context, data, cluster string, now time.Time) error {
	sc, err := sim.New("topics32", clock.Real{})
	if err != nil {
		return err
	}
	var topics []string
	for t := range topics32Rate {
		topics = append(topics, t)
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
	step := int64(collector.StepAgg)
	to := now.Unix() / step * step
	from := to - int64(15*24*time.Hour/time.Second)
	for _, kind := range []string{collector.KindTopicEnd, collector.KindTopicBytes} {
		var blocks []store.SeriesBlock
		for _, topic := range topics {
			var end int64
			for _, e := range sample.End[topic] {
				end += e
			}
			if end == 0 {
				return fmt.Errorf("the preset topics32 has no topic %s", topic)
			}
			g := topics32Rate[topic]
			for day := series.DayStart(from); day <= to; day += 86400 {
				vals := make([]int64, 86400/step)
				for i := range vals {
					vals[i] = series.Missing
					if t := day + int64(i)*step; t >= from && t <= to {
						v := max(float64(end)-g.rate*float64(to-t), 0)
						if kind == collector.KindTopicBytes {
							v *= g.bytes
						}
						vals[i] = int64(v)
					}
				}
				blocks = append(blocks, store.SeriesBlock{Key: topic, Start: day, Step: int32(step), Data: series.Encode(day, int32(step), vals)})
			}
		}
		if err := hist.PutSeries(ctx, kind, blocks); err != nil {
			return err
		}
	}
	return nil
}
