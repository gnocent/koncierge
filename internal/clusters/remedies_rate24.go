package clusters

import (
	"context"
	"slices"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
)

// rates24 is what the topics that a retention at risk is about produced over the last 24 hours, in msg/s, from the series of the ends
// of their partitions (a counter): the first and the last point of the day. A topic whose series holds less than two points or does
// not go forward is left out. Nothing without a topic at risk: the series is not read for the other problems.
func (c *Cluster) rates24(ctx context.Context, in diag.Input, nowMs int64) map[string]float64 {
	var topics []string
	for _, g := range in.Lags {
		if diag.AtRisk(g) && !slices.Contains(topics, g.Topic) {
			topics = append(topics, g.Topic)
		}
	}
	if len(topics) == 0 {
		return nil
	}
	to := nowMs / 1000
	blocks, err := c.coll.SeriesOf(ctx, collector.KindTopicEnd, topics, collector.StepAgg, to-86400, to)
	if err != nil {
		return nil
	}
	out := map[string]float64{}
	for topic, b := range blocks {
		pts := b.Points(to-86400, to+1)
		if len(pts) < 2 {
			continue
		}
		first, last := pts[0], pts[len(pts)-1]
		if last.T > first.T && last.V > first.V {
			out[topic] = float64(last.V-first.V) / float64(last.T-first.T)
		}
	}
	return out
}
