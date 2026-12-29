package clusters

import (
	"context"
	"math"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/dashboard"
	"koncierge/internal/series"
)

// usualTolerance is how far the mean of an hour may leave the band before it counts as out of it (3 %): the one place
// where the server decides it, the page only draws.
const usualTolerance = 0.03

// usualAlign aligns the usual band on the points of a curve. A point takes the bounds of its local hour (hourStart of
// its date, never its index: a reduced point carries the date of the last sample of its slice); a point of an hour
// without a known band has null bounds and is in (0). out is -1, 0 or 1 by the mean of the points of the hour against
// the bounds, with the tolerance. worst is the hour farthest from its band, null when none is out: the relative gap
// counts, and an hour above a band that ends at 0 is farther than any other (the page then says the gap in value).
// ok is false when no hour of the points has a band.
func usualAlign(pts []CurvePoint, hours []UsualHour, loc *time.Location) (data usualBandData, ok bool) {
	band := make(map[int64]Usual, len(hours))
	for _, h := range hours {
		if h.Known {
			band[h.Start] = h.Usual
		}
	}
	type acc struct {
		sum float64
		n   int
	}
	means := map[int64]*acc{}
	for _, p := range pts {
		h := hourStart(p.T, loc)
		if _, has := band[h]; !has {
			continue
		}
		a := means[h]
		if a == nil {
			a = &acc{}
			means[h] = a
		}
		a.sum += p.V
		a.n++
	}
	// the side of each hour (-1, 0, 1) and the worst one
	side := make(map[int64]int, len(means))
	var worst *usualWorst
	worstGap := 0.0
	for h, a := range means {
		u, mean := band[h], a.sum/float64(a.n)
		var bound float64
		switch {
		case mean > u.Hi*(1+usualTolerance):
			side[h], bound = 1, u.Hi
		case mean < u.Lo*(1-usualTolerance):
			side[h], bound = -1, u.Lo
		default:
			continue
		}
		gap := math.Inf(1)
		if bound != 0 {
			gap = math.Abs(mean-bound) / math.Abs(bound)
		}
		// among equal gaps (a band that ends at 0) the largest gap in value, then the earlier hour
		better := worst == nil || gap > worstGap ||
			gap == worstGap && (math.Abs(mean-bound) > math.Abs(worst.Value-worst.Bound) ||
				math.Abs(mean-bound) == math.Abs(worst.Value-worst.Bound) && h < worst.T)
		if better {
			worst, worstGap = &usualWorst{T: h, Value: mean, Bound: bound}, gap
		}
	}
	data = usualBandData{Lo: make([]*float64, len(pts)), Hi: make([]*float64, len(pts)), Out: make([]int, len(pts)), Worst: worst}
	for i, p := range pts {
		h := hourStart(p.T, loc)
		u, has := band[h]
		if !has {
			continue
		}
		ok = true
		lo, hi := u.Lo, u.Hi
		data.Lo[i], data.Hi[i], data.Out[i] = &lo, &hi, side[h]
	}
	return data, ok
}

// usualData adds the usual band to the answer of a curve: the series of the one object the block reads as it is is read
// again from the collection at the step of the aggregates, over the window and the 7 days before it, as the route of the
// band reads it. When the block does not read exactly one key, or no hour of the curve has a band yet, it says so.
func (h *handlers) usualData(ctx context.Context, c *Cluster, b dashboard.Block, see bool, out blockData) (blockData, error) {
	out.UsualMissing = true
	m, ok := dashboard.MeasureByName(b.Measure)
	if !ok || c.coll == nil || len(out.Objects) != 1 || out.Objects[0].Points == nil || out.Objects[0].Gone || b.Reduce == "sum" || b.Reduce == "max" {
		return out, nil
	}
	o := out.Objects[0]
	kind, keysOf := memberKeys(c, m, []string{o.Name})
	if len(keysOf[o.Name]) != 1 {
		return out, nil
	}
	key := keysOf[o.Name][0]
	rate, known := usualIsRate(kind, key)
	if !known {
		return out, nil
	}
	pts := *o.Points
	if len(pts) == 0 {
		return out, nil
	}
	now := h.reg.clk.Now()
	span := dashboard.WindowLen(b.Window)
	if span == 0 {
		span = time.Hour
	}
	from, to := now.Add(-span), now
	loc := c.usualLocation()
	// The days before the first hour, and a slot more for the first rate of a counter (as usual_band.go does).
	y, mo, d := from.In(loc).Date()
	start := time.Date(y, mo, d-usualBack, 0, 0, 0, 0, loc).Unix() - usualSlot
	blk, err := c.coll.Series(ctx, kind, key, collector.StepAgg, start, to.Unix())
	if err != nil {
		// the band is extra: a read that fails leaves the curve as it is, said without a band
		return out, nil
	}
	// Only the slices that are over: the open one holds the last sample of a slice that moves.
	over := (to.Unix()-int64(relGrace.Seconds()))/usualSlot*usualSlot - usualSlot
	if n := int((over-blk.Start)/usualSlot) + 1; n >= 0 && n < len(blk.Vals) {
		blk.Vals = blk.Vals[:n]
	}
	hours := usualBand(kind, key, []series.Block{blk}, rate, from, to, loc)
	// The band is in the unit of the curve: the unit of the store, then the scale of the measure.
	k := 1 / usualScale(kind)
	if m.Scale != 0 && m.Scale != 1 {
		k *= m.Scale
	}
	for i := range hours {
		hours[i].Value *= k
		hours[i].Lo *= k
		hours[i].Hi *= k
	}
	data, has := usualAlign(pts, hours, loc)
	if !has {
		return out, nil
	}
	out.Usual, out.UsualMissing = &data, false
	return out, nil
}
