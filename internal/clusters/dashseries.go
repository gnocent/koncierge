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
	out, err := h.blockSeriesRaw(ctx, c, kind, keys, reduce, from, to, past)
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
	counter, known := curveKinds[kind]
	if !known {
		return nil, api.BadRequest("unknown kind of curve: " + kind)
	}
	out := make(map[string][]CurvePoint, len(keys))
	switch reduce {
	case "each":
		for _, key := range keys {
			points, err := h.curveSeries(ctx, c, kind, key, from, to, past)
			if err != nil {
				return nil, err
			}
			out[key] = append([]CurvePoint{}, points...)
		}
		return out, nil
	case "sum", "max":
	default:
		return nil, api.BadRequest("reduce is each, sum or max")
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
	for _, key := range keys {
		b, ok := blocks[key]
		if !ok {
			continue
		}
		pts := h.framePoints(b, kind, step, from, to, past)
		if counter && step == collector.StepAgg && !past && len(pts) > 0 && pts[len(pts)-1].T+int64(step) > now {
			pts = pts[:len(pts)-1] // the slice in progress has no speed worth a sum
		}
		low := lowKinds[kind]
		vals := map[int64][]float64{}
		for _, v := range curveValues(pts, counter) {
			if v.T < from {
				continue
			}
			t := series.SpanStart(v.T, slot)
			vals[t] = append(vals[t], v.V)
		}
		for t, vs := range vals {
			perSlot[t] = append(perSlot[t], oneOf(vs, counter, low))
		}
	}
	scale := curveScale(kind)
	points := make([]CurvePoint, 0, len(perSlot))
	for t, vs := range perSlot {
		v := 0.0
		for i, x := range vs {
			switch {
			case reduce == "max" && (i == 0 || x > v):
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

// oneOf is the value of one series in a slice: the mean of the speeds of a counter, the peak of a gauge (the lowest
// for the kinds of lowKinds).
func oneOf(vs []float64, counter, low bool) float64 {
	v := vs[0]
	for _, x := range vs[1:] {
		switch {
		case counter:
			v += x
		case low:
			v = min(v, x)
		default:
			v = max(v, x)
		}
	}
	if counter {
		v /= float64(len(vs))
	}
	return v
}
