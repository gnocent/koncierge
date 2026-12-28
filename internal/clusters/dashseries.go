package clusters

import (
	"context"
	"slices"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/series"
)

// blockSeries are the series of a block of the dashboard over [from, to] (seconds), read from the collection as the
// route /curve reads them. With reduce "each" there is one series per key (the curve of the route, under the key);
// with "sum" or "max" there is one, under the key "sum" or "max", over slices of 5 min common to all the keys: the
// speeds of a counter, the values of a gauge. A key that has no measure in a slice is not in it, one that starts
// later makes no step; a key with no point at all is an empty series, not an error. past is the date past of the route.
func (h *handlers) blockSeries(ctx context.Context, c *Cluster, kind string, keys []string, reduce string, from, to int64, past bool) (map[string][]CurvePoint, error) {
	return h.blockSeriesScaled(ctx, c, kind, keys, reduce, from, to, past, 0)
}

// blockSeriesScaled is blockSeries with the points multiplied by scale (0 or 1: as they are), the way a measure of the
// catalogue is shown (Measure.Scale), so that a value and its series are in the same unit.
func (h *handlers) blockSeriesScaled(ctx context.Context, c *Cluster, kind string, keys []string, reduce string, from, to int64, past bool, scale float64) (map[string][]CurvePoint, error) {
	return h.blockSeriesSeen(ctx, c, kind, keys, reduce, from, to, past, scale, nil)
}

// blockSeriesSeen is blockSeriesScaled that, with "sum" or "max" and seen not nil, notes in seen the slices of 5 min
// where each key has a measure.
func (h *handlers) blockSeriesSeen(ctx context.Context, c *Cluster, kind string, keys []string, reduce string, from, to int64, past bool, scale float64, seen map[string]map[int64]bool) (map[string][]CurvePoint, error) {
	out, err := h.blockSeriesFold(ctx, c, kind, keys, reduce, from, to, past, seen, false)
	if err != nil || scale == 0 || scale == 1 {
		return out, err
	}
	for k, pts := range out {
		for i := range pts {
			pts[i].V *= scale
		}
		out[k] = pts
	}
	return out, nil
}

func (h *handlers) blockSeriesRaw(ctx context.Context, c *Cluster, kind string, keys []string, reduce string, from, to int64, past bool) (map[string][]CurvePoint, error) {
	return h.blockSeriesFold(ctx, c, kind, keys, reduce, from, to, past, nil, false)
}

// blockSeriesFine is blockSeriesSeen for the forms that take a mean of the series afterwards (a heatmap, peak hours, a horizon, a
// ranking, a before and after, small curves): with "each" the series are read without reduction (seriesFine), so that the
// mean of a column is that of the measures and not of the peaks of a cut to curveWidth points.
func (h *handlers) blockSeriesFine(ctx context.Context, c *Cluster, kind string, keys []string, reduce string, from, to int64, scale float64, seen map[string]map[int64]bool) (map[string][]CurvePoint, error) {
	out, err := h.blockSeriesFold(ctx, c, kind, keys, reduce, from, to, false, seen, true)
	if err != nil || scale == 0 || scale == 1 {
		return out, err
	}
	for _, pts := range out {
		for i := range pts {
			pts[i].V *= scale
		}
	}
	return out, nil
}

func (h *handlers) blockSeriesFold(ctx context.Context, c *Cluster, kind string, keys []string, reduce string, from, to int64, past bool, seen map[string]map[int64]bool, fine bool) (map[string][]CurvePoint, error) {
	counter, known := curveKinds[kind]
	if !known {
		return nil, api.BadRequest("unknown kind of curve: " + kind)
	}
	out := make(map[string][]CurvePoint, len(keys))
	switch reduce {
	case "each":
		for _, key := range keys {
			var points []CurvePoint
			var err error
			if fine {
				points, err = h.seriesFine(ctx, c, kind, key, from, to)
			} else {
				points, err = h.curveSeries(ctx, c, kind, key, from, to, past)
			}
			if err != nil {
				return nil, err
			}
			out[key] = append([]CurvePoint{}, points...)
		}
		return out, nil
	case "sum", "max", "min":
	default:
		return nil, api.BadRequest("reduce is each, sum or max")
	}
	if kind == KindBrokerRate {
		points, err := h.rateFold(ctx, c, keys, reduce, from, to, past, seen)
		out[reduce] = points
		return out, err
	}
	step := h.gridStep(c, kind, from)
	read := from
	if heldKinds[kind] {
		read -= heldFor
	}
	blocks, err := c.coll.SeriesOf(ctx, kind, keys, step, read, to)
	if err != nil {
		return nil, err
	}
	slot := int64(collector.StepAgg)
	now := h.reg.clk.Now().Unix()
	// perSlot[t] holds the value of each key that has one in the slice of 5 min starting at t.
	perSlot := map[int64][]float64{}
	present := map[string]map[int64]bool{} // the slices where each key has a measure
	for _, key := range keys {
		b, ok := blocks[key]
		if !ok {
			continue
		}
		pts := h.framePoints(b, kind, step, from, to, past)
		if counter && step == collector.StepAgg && !past && len(pts) > 0 && pts[len(pts)-1].T+int64(step) > now {
			pts = pts[:len(pts)-1] // the slice in progress has no speed worth a sum
		}
		f := foldOf(kind, key)
		vals := map[int64][]float64{}
		for _, v := range curveValues(pts, counter) {
			if v.T < from {
				continue
			}
			t := series.SpanStart(v.T, slot)
			vals[t] = append(vals[t], v.V)
		}
		for t, vs := range vals {
			perSlot[t] = append(perSlot[t], oneOf(vs, f))
			if present[key] == nil {
				present[key] = map[int64]bool{}
			}
			present[key][t] = true
			if seen != nil {
				if seen[key] == nil {
					seen[key] = map[int64]bool{}
				}
				seen[key][t] = true
			}
		}
	}
	if fine && reduce == "sum" && stockKinds[kind] {
		// A stock (a size, a count of replicas) summed with a member missing is not the stock, and the forms that read it
		// fine (the nine that say nothing of a member missing) leave it out: a slice where a key that
		// has begun has no measure (a broker that is stopped) gives no value. A key that has not begun is not missing.
		first, last := map[string]int64{}, map[string]int64{}
		for key, slots := range present {
			for t := range slots {
				if f, ok := first[key]; !ok || t < f {
					first[key] = t
				}
				last[key] = max(last[key], t)
			}
		}
		gone := map[string]bool{} // a topic that left the topology is not missing after its last point: it is gone
		if kind == collector.KindTopicBytes {
			if snap := c.coll.Latest(); snap.Topology != nil {
				there := map[string]bool{}
				for _, n := range snap.Topology.TopicNames() {
					there[n] = true
				}
				for key := range first {
					gone[key] = !there[key]
				}
			}
		}
		for t := range perSlot {
			for key, f := range first {
				if gone[key] && t > last[key] {
					continue
				}
				if t > f && !present[key][t] {
					delete(perSlot, t)
					break
				}
			}
		}
	}
	scale := curveScale(kind)
	points := make([]CurvePoint, 0, len(perSlot))
	for t, vs := range perSlot {
		v := 0.0
		for i, x := range vs {
			switch {
			case reduce == "max" && (i == 0 || x > v), reduce == "min" && (i == 0 || x < v):
				v = x
			case reduce == "sum":
				v += x
			}
		}
		points = append(points, CurvePoint{t, v / scale})
	}
	slices.SortFunc(points, func(a, b CurvePoint) int { return int(a.T - b.T) })
	out[reduce] = points
	return out, nil
}

// oneOf is the value of one series in a slice, as its fold says: the mean of the speeds of a counter or of a rate
// (the points of a slice being as far apart one as the other), the lowest or the peak of a gauge.
func oneOf(vs []float64, f fold) float64 {
	v := vs[0]
	for _, x := range vs[1:] {
		switch f {
		case foldRate, foldMean:
			v += x
		case foldLow:
			v = min(v, x)
		default:
			v = max(v, x)
		}
	}
	if f == foldRate || f == foldMean {
		v /= float64(len(vs))
	}
	return v
}

// blockSeriesOf is blockSeriesFine for the forms that take a mean (fine), blockSeriesSeen for the others.
func (h *handlers) blockSeriesOf(ctx context.Context, c *Cluster, fine bool, kind string, keys []string, reduce string, from, to int64, scale float64, seen map[string]map[int64]bool) (map[string][]CurvePoint, error) {
	if fine {
		return h.blockSeriesFine(ctx, c, kind, keys, reduce, from, to, scale, seen)
	}
	return h.blockSeriesSeen(ctx, c, kind, keys, reduce, from, to, false, scale, seen)
}
