package clusters

import (
	"context"
	"sort"

	"koncierge/internal/api"
	"koncierge/internal/dashboard"
)

// quadrantLogRatio is the ratio of the largest to the smallest strictly positive value of an axis above which the axis is
// drawn in log scale.
const quadrantLogRatio = 100

// quadrantHotLag is the size, in messages, above which a point whose size is a lag is hot.
const quadrantHotLag = 1e6

// dashQuadrant answers a block of the form quadrant: each object of the selection as a point, x and y the present values
// of measure and measure_y, size that of measure_size when there is one. An object with no value on an axis is left out;
// an unknown size leaves the size of its point null.
func (h *handlers) dashQuadrant(ctx context.Context, c *Cluster, b dashboard.Block, see bool, out blockData) (blockData, error) {
	q := &quadrantData{X: b.Measure, Y: b.MeasureY, Size: b.MeasureSize, Points: []quadrantPoint{}}
	out.Quadrant = q
	mx, ok := dashboard.MeasureByName(b.Measure)
	if !ok || b.MeasureY == "" {
		return out, nil
	}
	my, ok := dashboard.MeasureByName(b.MeasureY)
	if !ok {
		return out, nil
	}
	q.XUnit, q.YUnit = mx.Unit, my.Unit
	names, gone, _, err := h.resolveRender(ctx, b)
	if err != nil {
		return out, api.BadRequest(err.Error())
	}
	var alive []string
	for _, n := range names {
		if !gone[n] {
			alive = append(alive, n)
		}
	}
	kept, more, err := h.capNames(ctx, c, b, alive)
	if err != nil {
		return out, err
	}
	out.More = more
	xs, err := h.currentValues(ctx, c, mx, kept)
	if err != nil {
		return out, err
	}
	ys, err := h.currentValues(ctx, c, my, kept)
	if err != nil {
		return out, err
	}
	var sizes map[string]float64
	if b.MeasureSize != "" {
		ms, ok := dashboard.MeasureByName(b.MeasureSize)
		if ok {
			q.SizeUnit = ms.Unit
			if sizes, err = h.currentValues(ctx, c, ms, kept); err != nil {
				return out, err
			}
		}
	}
	quadrantShape(q, kept, xs, ys, sizes)
	return out, nil
}

// quadrantShape fills the points and the scales of q from the values of the objects `names`. An object missing from xs
// or ys is left out. The median of an axis is taken over the kept points (an even count: the mean of the two in the
// middle), and an axis is logarithmic when its strictly positive values span more than quadrantLogRatio. A point is hot
// when the size is a lag above quadrantHotLag.
func quadrantShape(q *quadrantData, names []string, xs, ys, sizes map[string]float64) {
	lag := q.Size == "group_lag" || q.Size == "topic_readers_lag"
	var vx, vy []float64
	for _, n := range names {
		x, okx := xs[n]
		y, oky := ys[n]
		if !okx || !oky {
			continue
		}
		p := quadrantPoint{Name: n, X: &x, Y: &y}
		if s, ok := sizes[n]; ok {
			p.Size = &s
			p.Hot = lag && s > quadrantHotLag
		}
		q.Points = append(q.Points, p)
		vx = append(vx, x)
		vy = append(vy, y)
	}
	q.LogX, q.LogY = spansLog(vx), spansLog(vy)
	q.MedianX, q.MedianY = quadrantMedian(vx), quadrantMedian(vy)
}

// spansLog says that the largest strictly positive value is more than quadrantLogRatio times the smallest.
func spansLog(v []float64) bool {
	lo, hi := 0.0, 0.0
	for _, x := range v {
		if x <= 0 {
			continue
		}
		if lo == 0 || x < lo {
			lo = x
		}
		if x > hi {
			hi = x
		}
	}
	return lo > 0 && hi/lo > quadrantLogRatio
}

// quadrantMedian is the median of v (the mean of the two in the middle for an even count), 0 for no value.
func quadrantMedian(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}
